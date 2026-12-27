package flarepayments

import "errors"

// Error e o erro de todas as funcoes da biblioteca. Use errors.As ou ErrorTypeOf.
type Error struct {
	Type    ErrorType
	Message string
	// Status HTTP. Zero quando nao houve resposta.
	Status int
	// Code devolvido pela API. A lista pode crescer.
	Code string
	// ReferenceID do pedido, em cobranca e saque.
	ReferenceID string
	// RetryAfter em segundos, quando a API pediu uma espera.
	RetryAfter int
}

func (e *Error) Error() string { return "flarepayments: " + string(e.Type) + ": " + e.Message }

// ErrorTypeOf devolve o tipo do erro, ou vazio se ele nao for da biblioteca.
func ErrorTypeOf(err error) ErrorType {
	var e *Error
	if errors.As(err, &e) {
		return e.Type
	}
	return ""
}

func argumento(mensagem string) error { return &Error{Type: ErrInvalidArgument, Message: mensagem} }
