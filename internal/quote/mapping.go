package quote

import (
	"strings"

	"whats-bot-estamparia/internal/nlu"
)

// Obs: hoje o NLU preenche ColorKind como:
// - "white_mescla" (branca/mescla)
// - "colors" (qualquer cor)
// Então NÃO dá pra identificar "preto", "marinho", etc apenas com ColorKind.

var coresProducaoPropria = map[string]struct{}{
	"preto":        {},
	"preta":        {},
	"marinho":      {},
	"azul marinho": {},
	"vermelho":     {},
	"vermelha":     {},
	"royal":        {},
	"azul royal":   {},
}

func inSet(set map[string]struct{}, v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	_, ok := set[v]
	return ok
}

func MapDraftToRequest(d nlu.Draft) (Request, string, bool) {
	// return: Request, extraMsg, ok

	if d.QtyTotal <= 0 {
		return Request{}, "", false
	}

	// fora do escopo (uniforme, nomes, etc)
	if d.HasPerShirtVariation {
		return Request{}, "vou confirmar com a confecção 🙂", false
	}

	method := "dtf"
	extra := ""

	// branca/mescla → sublimação
	if d.ColorKind == "white_mescla" {
		method = "sublimation"
		extra = "Obs: em cinza/mescla as cores podem não ficar 100% fiéis. Se quiser melhor qualidade, dá pra fazer em DTF (fica mais caro)."
	}

	// DTF
	if method == "dtf" {
		modelKey := ""

		switch d.Material {
		case "viscolycra":
			// baby look
			modelKey = "viscolycra_baby_P_XG"

		case "cotton":
			modelKey = "cotton_4k_colors_P_GG"

		default:
			// poliéster
			// BUG anterior: d.ColorKind não contém "preto/marinho/etc", então a produção própria nunca era escolhida.
			// Como o NLU hoje só diferencia "white_mescla" vs "colors", aqui usamos o modelo padrão.
			modelKey = "poly_4k_colors_P_GG"
		}

		return Request{
			Method:    "dtf",
			Size:      "a4",
			Placement: string(d.Placement),
			ModelKey:  modelKey,
			Qty:       d.QtyTotal,
		}, extra, true
	}

	// SUBLIMAÇÃO (MVP: sempre A4)
	return Request{
		Method:    "sublimation",
		Size:      "a4",
		Placement: string(d.Placement),
		ModelKey:  "poly_own_white_or_mescla_P_GG",
		Qty:       d.QtyTotal,
	}, extra, true
}
