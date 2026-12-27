package flarepayments

import (
	"encoding/json"
	"fmt"
	"math/big"
)

// leitor confere os campos da resposta e guarda o primeiro problema.
type leitor struct {
	dados map[string]any
	erro  *error
}

func (l *leitor) falhar(campo, motivo string) {
	if *l.erro == nil {
		*l.erro = fmt.Errorf("campo %s %s", campo, motivo)
	}
}

// campo devolve um ponteiro nulo quando o valor falta ou e nulo.
func campo[T any](l *leitor, nome string, obrigatorio, nulo bool) *T {
	bruto, existe := l.dados[nome]
	if bruto == nil {
		if (obrigatorio && !existe) || !nulo {
			l.falhar(nome, "ausente")
		}
		return nil
	}
	v, ok := bruto.(T)
	if !ok {
		l.falhar(nome, "com tipo inesperado")
		return nil
	}
	return &v
}

func valor[T any](p *T) T {
	if p == nil {
		var zero T // so chega aqui com erro registrado; o resultado e descartado
		return zero
	}
	return *p
}

func (l *leitor) texto(n string) string                   { return valor(campo[string](l, n, true, false)) }
func (l *leitor) textoOpcional(n string, o bool) *string  { return campo[string](l, n, o, true) }
func (l *leitor) logico(n string) bool                    { return valor(campo[bool](l, n, true, false)) }
func (l *leitor) inteiro(n string) int64                  { return valor(l.numero(n, true, false)) }
func (l *leitor) inteiroOpcional(n string, o bool) *int64 { return l.numero(n, o, true) }

func (l *leitor) numero(nome string, obrigatorio, nulo bool) *int64 {
	n := campo[json.Number](l, nome, obrigatorio, nulo)
	if n == nil {
		return nil
	}
	v, err := n.Int64()
	if err != nil {
		l.falhar(nome, "nao e inteiro")
		return nil
	}
	return &v
}

// reais devolve o valor como texto com duas casas, sem ponto flutuante.
func (l *leitor) reais(nome string) string {
	n := campo[json.Number](l, nome, true, false)
	if n == nil {
		return ""
	}
	v, ok := new(big.Rat).SetString(n.String())
	if !ok || !new(big.Rat).Mul(v, big.NewRat(100, 1)).IsInt() {
		l.falhar(nome, "com casas decimais inesperadas")
		return ""
	}
	return v.FloatString(2)
}

func (l *leitor) objeto(nome string) *leitor {
	return &leitor{dados: valor(campo[map[string]any](l, nome, true, false)), erro: l.erro}
}

func lerLista[T any](l *leitor, nome string, ler func(*leitor) T) []T {
	itens := valor(campo[[]any](l, nome, true, false))
	r := make([]T, 0, len(itens))
	for _, item := range itens {
		m, ok := item.(map[string]any)
		if !ok {
			l.falhar(nome, "com item inesperado")
			break
		}
		r = append(r, ler(&leitor{dados: m, erro: l.erro}))
	}
	return r
}

func decodificar[T any](ler func(*leitor) T, dados any) (T, error) {
	var erro error
	m, ok := dados.(map[string]any)
	if !ok {
		var zero T
		return zero, fmt.Errorf("a resposta nao e um objeto")
	}
	r := ler(&leitor{dados: m, erro: &erro})
	return r, erro
}
