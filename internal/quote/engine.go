package quote

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
)

type EngineConfig struct {
	QuoteEngine QuoteEngine `json:"quote_engine"`
}

type QuoteEngine struct {
	ArtValue          float64 `json:"art_value"`
	MinQtyForArtSplit int     `json:"min_qty_for_art_split"`

	DTF         map[string]any `json:"dtf"`         // a4/a3 -> placement -> modelKey -> price
	Sublimation map[string]any `json:"sublimation"` // a4 -> placement -> modelKey -> price
}

type Request struct {
	Method    string // "dtf" | "sublimation"
	Size      string // "a4" | "a3"
	Placement string // "front_only" | "front_and_back"
	ModelKey  string // ex: "poly_own_colors_P_GG"
	Qty       int
}

type Result struct {
	Ready  bool
	Reason string

	Qty          int
	ArtValue     float64
	ArtPerUnit   float64
	FixedPerUnit float64
	UnitPrice    float64
	Total        float64
}

func LoadEngineConfigFromBusinessRules(path string) (*EngineConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg EngineConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func (e QuoteEngine) Quote(req Request) (Result, error) {
	if req.Qty <= 0 {
		return Result{Ready: false, Reason: "quantidade inválida"}, nil
	}

	fixed, ok := e.lookupFixed(req)
	if !ok {
		return Result{Ready: false, Reason: "combinação não encontrada (modelo/tamanho/posição)"}, nil
	}

	// regra: só aplica arte/quantidade a partir de MinQtyForArtSplit
	artPerUnit := 0.0
	if req.Qty >= e.MinQtyForArtSplit && e.MinQtyForArtSplit > 0 && e.ArtValue > 0 {
		artPerUnit = e.ArtValue / float64(req.Qty)
	}

	unit := fixed + artPerUnit
	total := unit * float64(req.Qty)

	return Result{
		Ready:        true,
		Qty:          req.Qty,
		ArtValue:     e.ArtValue,
		ArtPerUnit:   round2(artPerUnit),
		FixedPerUnit: round2(fixed),
		UnitPrice:    round2(unit),
		Total:        round2(total),
	}, nil
}

// lookupFixed busca o valor fixo por modelo.
func (e QuoteEngine) lookupFixed(req Request) (float64, bool) {
	var root map[string]any

	switch req.Method {
	case "dtf":
		root = e.DTF
	case "sublimation":
		root = e.Sublimation
	default:
		return 0, false
	}

	// caminho: size -> placement -> modelKey
	sizeMap, ok := getMap(root, req.Size)
	if !ok {
		return 0, false
	}
	placeMap, ok := getMap(sizeMap, req.Placement)
	if !ok {
		return 0, false
	}

	v, ok := placeMap[req.ModelKey]
	if !ok {
		return 0, false
	}

	return asFloat64(v)
}

// helpers

func getMap(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	mv, ok := v.(map[string]any)
	return mv, ok
}

func asFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func round2(x float64) float64 {
	return math.Round(x*100) / 100
}

var ErrNotReady = errors.New("quote not ready")

func (r Result) HumanSummary(method, size, placement, modelKey string) string {
	pos := map[string]string{
		"front_only":     "só frente",
		"front_and_back": "frente e costas",
	}[placement]
	if pos == "" {
		pos = placement
	}
	return fmt.Sprintf("%dx %s %s %s (%s)", r.Qty, method, size, pos, modelKey)
}
