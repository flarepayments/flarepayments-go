# SDK Flare Payments para Go

Requer Go 1.22 ou superior.

> Toda chamada é real: cobrança cria Pix ou boleto e saque movimenta saldo. Use a chave de API somente no servidor.

## Instalação

```sh
go get github.com/flarepayments/flarepayments-go
```

## Começo

```go
import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/flarepayments/flarepayments-go"
)
```

## Cobrança

Gere um UUID para cada pedido e grave no seu banco antes de chamar. Com o mesmo `ReferenceID`, repetir a chamada devolve a cobrança que já existe. Valores em centavos.

```go
ctx := context.Background()
flare, err := flarepayments.New(os.Getenv("FLARE_API_KEY"))
if err != nil {
	log.Fatal(err)
}
cobranca, err := flare.Charges.Create(ctx, flarepayments.ChargeRequest{
	Amount:        1000,
	PaymentMethod: "pix",
	ReferenceID:   flarepayments.Ptr("7c9e6679-7425-40de-944b-e07fc1f90ae7"),
	Customer: &flarepayments.CustomerInput{
		Name:     flarepayments.Ptr("Maria Silva"),
		Email:    flarepayments.Ptr("maria@example.com"),
		Document: flarepayments.Ptr("12345678909"),
	},
})
if flarepayments.ErrorTypeOf(err) == flarepayments.ErrUncertain {
	log.Fatal("Resultado incerto. Repita com o mesmo ReferenceID: ", err)
} else if err != nil {
	log.Fatal(err)
}
fmt.Println(cobranca.UUID, *cobranca.PixCopyPaste)
```

Sem `ReferenceID`, a biblioteca nunca repete a criação. Se você enviou `ReferenceID` e ele voltou vazio na resposta, a cobrança foi criada, mas a API não confirmou a proteção contra repetição: não repita a chamada.

## Saque

O `ReferenceID` é obrigatório e precisa ser diferente em cada saque.

```go
saque, err := flare.Withdrawals.Create(ctx, flarepayments.PayoutRequest{
	ReferenceID: "0b9f3c1e-5d1c-4f53-9a55-0a8f3f6f3b11",
	AmountCents: 5000,
	PixKey:      "maria@example.com",
	PixKeyType:  "email",
})
if err != nil {
	log.Fatal(err)
}
fmt.Println(saque.PayoutID, saque.Status)
```

Confira o status da resposta. Saque recusado não gera erro: ele volta como `failed`, e o valor retorna ao saldo. Para tentar de novo, use um `ReferenceID` novo.

## Listagem

As páginas são buscadas conforme o uso.

```go
err = flare.Charges.ListAll(ctx, flarepayments.ListFilters{Status: "paid"}, func(c flarepayments.Charge) error {
	fmt.Println(c.ID, c.Amount)
	return nil
})
if err != nil {
	log.Fatal(err)
}
```

## Webhook

Passe o corpo original, antes de converter o JSON. A biblioteca confere a assinatura e recusa avisos com mais de 5 minutos.

```go
func receber(corpo []byte, cabecalhos http.Header) error {
	evento, err := flarepayments.VerifyWebhook(corpo, cabecalhos, os.Getenv("FLARE_WEBHOOK_SECRET"))
	if err != nil {
		return err
	}
	fmt.Println(evento.Event, evento.EventID)
	return nil
}
```

O mesmo evento pode chegar mais de uma vez: guarde o `EventID` e ignore os repetidos. Os valores do webhook vêm em reais, como texto com duas casas.

## Erros

| Erro | Significado |
|---|---|
| `ErrAuthentication` | Chave ausente, inválida ou revogada. |
| `ErrPermission` | A conta ou a chave não tem permissão. |
| `ErrNotFound` | Não encontrado. |
| `ErrValidation` | Dados recusados pela API. |
| `ErrConflict` | Conflito com outra operação. |
| `ErrInsufficientBalance` | Saldo disponível insuficiente para o saque. |
| `ErrRejected` | A API respondeu que o provedor recusou o saque. |
| `ErrRateLimit` | Limite de requisições atingido. |
| `ErrServer` | Falha da API em uma consulta. |
| `ErrConnection` | Falha de conexão em uma consulta. |
| `ErrUncertain` | A cobrança ou o saque pode ter sido criado. Não crie outro. |
| `ErrProcessing` | O boleto existe e ainda está em registro. Repita depois com o mesmo `ReferenceID`. |
| `ErrInvalidResponse` | A resposta não segue o contrato da API. |
| `ErrInvalidArgument` | Pedido recusado antes do envio. |
| `ErrSignature` | Assinatura ou horário do webhook inválido. |

No resultado incerto, repita com o mesmo `ReferenceID` e os mesmos dados. Um `ReferenceID` novo pode cobrar ou sacar duas vezes.

Consultas são repetidas até 2 vezes em falha de conexão, limite de requisições ou erro da API. Cobrança e saque seguem a mesma regra somente com `ReferenceID`.

Documentação da API: https://docs.flarepayments.com

## Licença

MIT. Veja o arquivo `LICENSE`.
