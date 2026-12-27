// Package flarepayments e o SDK Flare Payments para Go.
//
// Toda chamada e real: cobranca cria Pix ou boleto e saque movimenta saldo.
package flarepayments

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

type opcoes struct {
	base       string
	timeout    time.Duration
	repeticoes int
}

// Option ajusta o cliente.
type Option func(*opcoes)

// WithBaseURL troca o endereco da API. So https, ou localhost em teste.
func WithBaseURL(endereco string) Option { return func(o *opcoes) { o.base = endereco } }

// WithTimeout muda o tempo maximo por tentativa. Padrao: 60 segundos.
func WithTimeout(t time.Duration) Option { return func(o *opcoes) { o.timeout = t } }

// WithMaxRetries muda as repeticoes automaticas. Padrao: 2.
// Cobranca sem ReferenceID nunca e repetida.
func WithMaxRetries(n int) Option { return func(o *opcoes) { o.repeticoes = n } }

// Client da API Flare Payments.
type Client struct {
	Charges      *Charges
	Withdrawals  *Withdrawals
	Balance      *BalanceService
	Transactions *Transactions
}

// New cria o cliente com a chave de API.
func New(apiKey string, ajustes ...Option) (*Client, error) {
	o := opcoes{base: "https://api.flarepayments.com/v1", timeout: 60 * time.Second, repeticoes: 2}
	for _, f := range ajustes {
		f(&o)
	}
	c, err := novoCliente(apiKey, o)
	if err != nil {
		return nil, err
	}
	return &Client{Charges: &Charges{c}, Withdrawals: &Withdrawals{c}, Balance: &BalanceService{c}, Transactions: &Transactions{c}}, nil
}

// Ptr devolve um ponteiro para o valor, para preencher campo opcional.
func Ptr[T any](v T) *T { return &v }

var (
	formatoUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	formatoID   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func conferirID(id string) error {
	if !formatoID.MatchString(id) {
		return argumento("identificador vazio ou invalido")
	}
	return nil
}

// ListFilters filtra as listagens. Campo vazio nao e enviado.
type ListFilters struct {
	// Limit de 1 a 100.
	Limit int
	// StartingAfter e o ID do ultimo item da pagina anterior.
	StartingAfter string
	// CreatedGTE e CreatedLTE em ISO 8601.
	CreatedGTE, CreatedLTE string
	PaymentMethod          string
	Status                 string
	// Type vale so para transacoes: charge ou withdrawal.
	Type string
}

func (f ListFilters) valores() url.Values {
	v := url.Values{}
	if f.Limit != 0 {
		v.Set("limit", strconv.Itoa(f.Limit))
	}
	for nome, x := range map[string]string{"starting_after": f.StartingAfter, "created[gte]": f.CreatedGTE, "created[lte]": f.CreatedLTE,
		"payment_method": f.PaymentMethod, "status": f.Status, "type": f.Type} {
		if x != "" {
			v.Set(nome, x)
		}
	}
	return v
}

func todas[T any](f ListFilters, buscar func(ListFilters) ([]T, bool, error), id func(T) string, usar func(T) error) error {
	vistos := map[string]bool{"": true, f.StartingAfter: true}
	for {
		itens, mais, err := buscar(f)
		if err != nil {
			return err
		}
		// Confere a pagina inteira antes de entregar: um item repetido poderia ser somado duas vezes.
		for _, item := range itens {
			if vistos[id(item)] {
				return &Error{Type: ErrInvalidResponse, Message: "a paginacao repetiu um item"}
			}
			vistos[id(item)] = true
		}
		if mais && len(itens) == 0 {
			return &Error{Type: ErrInvalidResponse, Message: "a paginacao nao avancou"}
		}
		for _, item := range itens {
			if err := usar(item); err != nil {
				return err
			}
		}
		if !mais {
			return nil
		}
		f.StartingAfter = id(itens[len(itens)-1])
	}
}

// Charges reune as cobrancas.
type Charges struct{ c *cliente }

// Create cria uma cobranca Pix ou boleto. Valores em centavos.
// Grave o ReferenceID antes de chamar: com ele, repetir nao cobra duas vezes.
func (s *Charges) Create(ctx context.Context, dados ChargeRequest) (*CreatedCharge, error) {
	if dados.ReferenceID != nil && !formatoUUID.MatchString(*dados.ReferenceID) {
		return nil, argumento("ReferenceID precisa ser um UUID")
	}
	if dados.PaymentMethod != "pix" && dados.PaymentMethod != "boleto" {
		return nil, argumento("PaymentMethod precisa ser pix ou boleto")
	}
	p := pedido{metodo: "POST", caminho: "/charges", corpo: dados, referencia: valor(dados.ReferenceID)}
	return pedir(ctx, s.c, p, func(l *leitor) CreatedCharge {
		c := lerCreatedCharge(l)
		if !c.Success {
			l.falhar("success", "diferente de true")
		}
		if dados.PaymentMethod == "pix" && (c.FeeCents == nil || c.NetCents == nil || c.PixCopyPaste == nil) {
			l.falhar("do Pix", "ausente")
		}
		if dados.PaymentMethod == "boleto" && (c.BoletoURL == nil || c.Barcode == nil) {
			l.falhar("do boleto", "ausente")
		}
		return c
	})
}

// Get consulta uma cobranca.
func (s *Charges) Get(ctx context.Context, id string) (*ChargeDetail, error) {
	if err := conferirID(id); err != nil {
		return nil, err
	}
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/charges/" + id}, lerChargeDetail)
}

// Status consulta so o status. Use Paid para liberar o produto ou servico.
func (s *Charges) Status(ctx context.Context, id string) (*ChargeStatus, error) {
	if err := conferirID(id); err != nil {
		return nil, err
	}
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/charges/" + id + "/status"}, lerChargeStatus)
}

// List devolve uma pagina.
func (s *Charges) List(ctx context.Context, f ListFilters) (*ChargePage, error) {
	if f.Type != "" {
		return nil, argumento("Type vale so para transacoes")
	}
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/charges", filtros: f.valores()}, lerChargePage)
}

// ListAll percorre todas as paginas. Um erro devolvido por usar interrompe a busca.
func (s *Charges) ListAll(ctx context.Context, f ListFilters, usar func(Charge) error) error {
	return todas(f, func(f ListFilters) ([]Charge, bool, error) {
		p, err := s.List(ctx, f)
		if err != nil {
			return nil, false, err
		}
		return p.Data, p.HasMore, nil
	}, func(c Charge) string { return c.ID }, usar)
}

// Withdrawals reune os saques.
type Withdrawals struct{ c *cliente }

// Create solicita um saque via Pix. Valores em centavos.
func (s *Withdrawals) Create(ctx context.Context, dados PayoutRequest) (*Payout, error) {
	if !formatoUUID.MatchString(dados.ReferenceID) {
		return nil, argumento("ReferenceID precisa ser um UUID")
	}
	return pedir(ctx, s.c, pedido{metodo: "POST", caminho: "/withdrawals", corpo: dados, referencia: dados.ReferenceID}, lerPayout)
}

// Get consulta um saque.
func (s *Withdrawals) Get(ctx context.Context, payoutID string) (*Payout, error) {
	if err := conferirID(payoutID); err != nil {
		return nil, err
	}
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/withdrawals/" + payoutID}, lerPayout)
}

// BalanceService consulta o saldo.
type BalanceService struct{ c *cliente }

// Get devolve Available e Pending em centavos. Summary e so para exibicao.
func (s *BalanceService) Get(ctx context.Context) (*Balance, error) {
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/balance"}, lerBalance)
}

// Transactions reune cobrancas e saques.
type Transactions struct{ c *cliente }

// List devolve uma pagina.
func (s *Transactions) List(ctx context.Context, f ListFilters) (*TransactionPage, error) {
	return pedir(ctx, s.c, pedido{metodo: "GET", caminho: "/transactions", filtros: f.valores()}, lerTransactionPage)
}

// ListAll percorre todas as paginas. Um erro devolvido por usar interrompe a busca.
func (s *Transactions) ListAll(ctx context.Context, f ListFilters, usar func(Transaction) error) error {
	return todas(f, func(f ListFilters) ([]Transaction, bool, error) {
		p, err := s.List(ctx, f)
		if err != nil {
			return nil, false, err
		}
		return p.Data, p.HasMore, nil
	}, func(t Transaction) string { return t.ID }, usar)
}
