package flarepayments

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Version da biblioteca.
const Version = "0.1.0"

const incertoMsg = "resultado incerto: a operacao pode ter sido concluida. Nao crie outra. Repita com o mesmo ReferenceID ou consulte antes"

type cliente struct {
	chave      func() string // funcao, para a chave nao aparecer em impressao
	base       string
	http       *http.Client
	repeticoes int
}

func novoCliente(chave string, o opcoes) (*cliente, error) {
	if chave == "" || strings.ContainsFunc(chave, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
		return nil, argumento("chave de API vazia ou invalida")
	}
	u, err := url.Parse(o.base)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(o.base, "?#") ||
		!(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return nil, argumento("o endereco da API precisa usar https, sem consulta (?) nem fragmento (#)")
	}
	transporte := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		// Conexao nova a cada pedido: o Go reenvia por conta propria em conexao reaproveitada.
		DisableKeepAlives: true,
		// So HTTP/1.1: em HTTP/2, o Go reenvia o POST sozinho quando o servidor derruba o pedido.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
	return &cliente{
		chave: func() string { return chave }, base: strings.TrimRight(o.base, "/"), repeticoes: max(0, o.repeticoes),
		http: &http.Client{Transport: transporte, Timeout: o.timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

type pedido struct {
	metodo, caminho string
	filtros         url.Values
	corpo           any
	referencia      string
}

func (c *cliente) enviar(ctx context.Context, p pedido, corpo []byte) (status int, dados []byte, espera int) {
	endereco := c.base + p.caminho
	if len(p.filtros) > 0 {
		endereco += "?" + p.filtros.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, p.metodo, endereco, bytes.NewReader(corpo))
	if err != nil {
		return 0, nil, -1
	}
	req.Header.Set("Authorization", "Bearer "+c.chave())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "flarepayments-sdk-go/"+Version)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, -1
	}
	defer resp.Body.Close()
	if dados, err = io.ReadAll(resp.Body); err != nil {
		return 0, nil, -1
	}
	espera = -1
	if n, err := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 30); err == nil {
		espera = int(n)
	}
	return resp.StatusCode, dados, espera
}

func converter(dados []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(dados))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, errors.New("o conteudo nao e JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("o conteudo nao e JSON")
	}
	return v, nil
}

func pedir[T any](ctx context.Context, c *cliente, p pedido, ler func(*leitor) T) (*T, error) {
	var corpo []byte
	if p.corpo != nil {
		var err error
		if corpo, err = json.Marshal(p.corpo); err != nil {
			return nil, argumento("os dados nao puderam ser convertidos em JSON")
		}
	}
	criacao, incerto := corpo != nil, false
	for tentativa := 1; ; tentativa++ {
		status, dados, espera := c.enviar(ctx, p, corpo)
		if status >= 200 && status < 300 {
			v, err := converter(dados)
			if err == nil {
				var r T
				if r, err = decodificar(ler, v); err == nil {
					return &r, nil
				}
			}
			if criacao {
				return nil, &Error{Type: ErrUncertain, Message: incertoMsg, Status: status, ReferenceID: p.referencia}
			}
			return nil, &Error{Type: ErrInvalidResponse, Message: "resposta invalida: " + err.Error(), Status: status}
		}
		codigo, mensagem := lerErro(dados)
		cobranca := criacao && p.caminho == "/charges"
		recusado := criacao && !cobranca && status == 502 && codigo == "provider_rejected"
		semCodigo := cobranca && status == 409 && !legivel.MatchString(codigo)
		if criacao && !recusado && (status < 400 || status >= 500 || semCodigo) {
			incerto = true
		}
		repete := !recusado && (status == 0 || status == 429 || status == 500 || status == 502 || status == 503 || status == 504)
		if repete && tentativa <= c.repeticoes && (!criacao || p.referencia != "") && espera <= 60 {
			pausa := time.Duration(espera) * time.Second
			if espera < 0 {
				pausa = time.Duration(float64(min(8*time.Second, 250*time.Millisecond<<min(tentativa, 6))) * (0.5 + rand.Float64()/2))
			}
			relogio := time.NewTimer(pausa)
			select {
			case <-relogio.C:
				continue
			case <-ctx.Done():
				relogio.Stop()
			}
		}
		return nil, c.erro(status, codigo, mensagem, incerto, recusado, p.referencia, max(0, espera))
	}
}

// legivel diz se o codigo do erro e um nome, e nao sobra de um corpo estragado.
var legivel = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// lerErro devolve o codigo e a mensagem como vieram.
func lerErro(dados []byte) (string, string) {
	if v, err := converter(dados); err == nil {
		if raiz, ok := v.(map[string]any); ok {
			c, m := raiz["error"], raiz["message"] // formato antigo
			if novo, ok := raiz["error"].(map[string]any); ok {
				c, m = novo["code"], novo["message"]
			}
			codigo, _ := c.(string)
			mensagem, _ := m.(string)
			return codigo, mensagem
		}
	}
	return "", ""
}

func (c *cliente) erro(status int, codigo, mensagem string, incerto, recusado bool, referencia string, espera int) error {
	limpo := func(v string) string { return strings.ReplaceAll(v, c.chave(), "[chave]") }
	e := &Error{Status: status, Code: limpo(codigo), Message: limpo(mensagem), ReferenceID: referencia, RetryAfter: espera}
	if mensagem == "" {
		e.Message = fmt.Sprintf("a API respondeu %d", status)
	}
	switch {
	case codigo == "boleto_processing":
		e.Type = ErrProcessing
	case incerto || codigo == "charge_processing":
		e.Type, e.Message = ErrUncertain, incertoMsg
	case recusado:
		e.Type = ErrRejected
	case codigo == "insufficient_balance":
		e.Type = ErrInsufficientBalance
	case status == 0:
		e.Type, e.Message = ErrConnection, "falha de conexao com a API"
	case status < 400:
		e.Type = ErrInvalidResponse
	case status >= 500:
		e.Type = ErrServer
	case status == 401:
		e.Type = ErrAuthentication
	case status == 403:
		e.Type = ErrPermission
	case status == 404:
		e.Type = ErrNotFound
	case status == 409:
		e.Type = ErrConflict
	case status == 429:
		e.Type = ErrRateLimit
	default:
		e.Type = ErrValidation
	}
	return e
}
