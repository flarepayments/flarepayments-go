package flarepayments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"
)

// WebhookEvent e um evento com a assinatura conferida.
type WebhookEvent struct {
	Event string
	// EventID identifica o evento. O mesmo evento pode chegar mais de uma vez: guarde este valor.
	EventID   string
	CreatedAt string
	// Data com valores em reais, como texto. Nulo em evento que esta versao nao conhece: use RawBody.
	Data    *WebhookData
	RawBody []byte
}

// VerifyWebhook confere a assinatura e devolve o evento.
// Passe o corpo original, antes de converter o JSON.
func VerifyWebhook(body []byte, headers http.Header, secret string) (*WebhookEvent, error) {
	if secret == "" {
		return nil, argumento("o secret do webhook esta vazio")
	}
	recusar := func(m string) (*WebhookEvent, error) { return nil, &Error{Type: ErrSignature, Message: m} }
	horario := headers.Get("X-Flare-Timestamp")
	segundos, err := strconv.ParseUint(horario, 10, 40)
	if err != nil || headers.Get("X-Flare-Signature") == "" {
		return recusar("cabecalho de assinatura ausente ou invalido")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(horario + "."))
	mac.Write(body)
	if !hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(headers.Get("X-Flare-Signature"))) {
		return recusar("a assinatura nao confere")
	}
	if d := time.Now().Unix() - int64(segundos); d > 300 || d < -300 {
		return recusar("o horario do webhook esta fora do limite")
	}
	v, err := converter(body)
	if err != nil {
		return nil, &Error{Type: ErrInvalidResponse, Message: "webhook invalido: " + err.Error()}
	}
	e, err := decodificar(func(l *leitor) WebhookEvent {
		e := WebhookEvent{Event: l.texto("event"), EventID: l.texto("event_id"), CreatedAt: l.texto("created_at"), RawBody: body}
		switch e.Event {
		case "transaction.paid", "withdrawal.completed", "withdrawal.failed":
			d := lerWebhookData(l.objeto("data"))
			e.Data = &d
		}
		return e
	}, v)
	if err != nil {
		return nil, &Error{Type: ErrInvalidResponse, Message: "webhook invalido: " + err.Error()}
	}
	return &e, nil
}
