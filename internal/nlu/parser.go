package nlu

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Method string

const (
	MethodUnknown Method = ""
	MethodDTF     Method = "dtf"
	MethodSub     Method = "sublimation"
)

type Placement string

const (
	PlaceUnknown      Placement = ""
	PlaceFrontOnly    Placement = "front_only"
	PlaceFrontAndBack Placement = "front_and_back"
)

type PaperSize string

const (
	SizeUnknown PaperSize = ""
	SizeA4      PaperSize = "a4"
	SizeA3      PaperSize = "a3"
)

// Draft é o “pedido em construção” (serve pra mensagem picada).
type Draft struct {
	// Quantidades
	QtyTotal int
	SizeGrid map[string]int // "P","M","G","GG","XG","PP"

	// Seleções
	Method    Method
	Paper     PaperSize
	Placement Placement

	// Regras de modelo (você decidiu MVP adulto apenas)
	Audience  string // "adult" | "kids" | "" (se precisar perguntar)
	ColorKind string // "white_mescla" | "colors" | "" (pra sublimação e dtf)
	Material  string // "poly" | "cotton" | "viscolycra" | "" (pra dtf)

	HasPerShirtVariation bool // nomes/cargos diferentes por camisa
	DesignCountHint      int  // se ele mencionar 2+ artes diferentes (raro)

	// Normalizações / flags
	HasQuoteIntent bool // detectou intenção de orçamento
}

func NewDraft() Draft {
	return Draft{
		SizeGrid: map[string]int{},
	}
}

func (d *Draft) Merge(u Draft) {
	// merge conservador: só sobrescreve quando o update tem valor
	if u.QtyTotal > 0 {
		d.QtyTotal = u.QtyTotal
	}
	for k, v := range u.SizeGrid {
		if v > 0 {
			d.SizeGrid[k] = v
		}
	}
	if u.Method != MethodUnknown {
		d.Method = u.Method
	}
	if u.Paper != SizeUnknown {
		d.Paper = u.Paper
	}
	if u.Placement != PlaceUnknown {
		d.Placement = u.Placement
	}
	if u.Audience != "" {
		d.Audience = u.Audience
	}
	if u.ColorKind != "" {
		d.ColorKind = u.ColorKind
	}
	if u.Material != "" {
		d.Material = u.Material
	}
	if u.HasQuoteIntent {
		d.HasQuoteIntent = true
	}

	if u.HasPerShirtVariation {
		d.HasPerShirtVariation = true
	}
	if u.DesignCountHint > d.DesignCountHint {
		d.DesignCountHint = u.DesignCountHint
	}

	// se temos grade, recalcula total
	if len(d.SizeGrid) > 0 {
		d.QtyTotal = sumGrid(d.SizeGrid)
	}
}

func sumGrid(g map[string]int) int {
	total := 0
	for _, v := range g {
		total += v
	}
	return total
}

// MissingQuestions retorna 1–2 perguntas curtas (como você quer no bot).
func (d Draft) MissingQuestions() []string {
	var miss []string

	// Método
	if d.Method == MethodUnknown {
		miss = append(miss, "Vai ser DTF ou sublimação?")
	}

	// Público (você disse que às vezes precisa perguntar)
	if d.Audience == "" {
		miss = append(miss, "É adulto ou infantil?")
	}

	// Quantidade (ou grade)
	if d.QtyTotal == 0 {
		miss = append(miss, "Qual a quantidade? (pode mandar em grade tipo: 5P 7M 3G 2GG)")
	}

	// limita a 2 (seu requisito de não virar textão)
	if len(miss) > 2 {
		return miss[:2]
	}
	return miss
}

func (d Draft) IsReadyForQuote() bool {
	if d.QtyTotal == 0 || d.Method == MethodUnknown || d.Audience == "" {
		return false
	}
	switch d.Method {
	case MethodSub:
		// MVP: sublimação sempre A4
		return d.Placement != PlaceUnknown && d.ColorKind != ""
	case MethodDTF:
		return d.Paper != SizeUnknown && d.Placement != PlaceUnknown && d.Material != "" && d.ColorKind != ""
	default:
		return false
	}
}

// ParseUpdate extrai o que conseguir de uma mensagem.
func ParseUpdate(text string) Draft {
	t := normalize(text)

	u := NewDraft()

	// variação por camiseta / múltiplas artes (sai do automático)
	if containsAny(t,
		"cada", "cada uma", "cada camisa", "cada camiseta",
		"nomes diferentes", "nome em cada", "um nome em cada",
		"cargo", "cargos", "funcao", "funcoes", "setor", "setores",
		"repositor", "padaria", "caixa",
		"personalizar com nome", "personalizada com nome",
		"lista de nomes", "nomes:", "cargos:",
	) {
		u.HasPerShirtVariation = true
		u.HasQuoteIntent = true
	}

	// dica de múltiplas artes (ex: "3 artes", "duas artes diferentes")
	if containsAny(t, "2 artes", "duas artes", "3 artes", "tres artes", "várias artes", "varias artes", "artes diferentes") {
		u.DesignCountHint = 2
		u.HasQuoteIntent = true
	}

	// intenção de orçamento
	if containsAny(t, "orc", "orçamento", "preço", "valor", "quanto fica", "quanto sai", "cotacao", "cotação") {
		u.HasQuoteIntent = true
	}

	// método
	if containsAny(t, "dtf") {
		u.Method = MethodDTF
		u.HasQuoteIntent = true
	}
	if containsAny(t, "sublim", "sublimação", "sublimacao") {
		u.Method = MethodSub
		u.HasQuoteIntent = true
	}

	// papel A4/A3
	if containsAny(t, "a4") {
		u.Paper = SizeA4
	}
	if containsAny(t, "a3") {
		u.Paper = SizeA3
	}

	// frente/costas
	if containsAny(t, "frente e costas", "frente costas", "frente+costas", "dos dois lados", "2 lados", "duas faces") {
		u.Placement = PlaceFrontAndBack
	}
	if u.Placement == PlaceUnknown && containsAny(t, "so frente", "só frente", "apenas frente", "frente") {
		u.Placement = PlaceFrontOnly
	}
	// “só costas” cai em front_only também (mesma tabela que você descreveu)
	if u.Placement == PlaceUnknown && containsAny(t, "so costas", "só costas", "apenas costas", "costas") {
		u.Placement = PlaceFrontOnly
	}

	// adulto/infantil
	if containsAny(t, "adulto", "adulta") {
		u.Audience = "adult"
	}
	if containsAny(t, "infantil", "crianca", "criança", "kids") {
		u.Audience = "kids"
	}

	// cor (simplificado)
	if containsAny(t, "branca", "mescla") {
		u.ColorKind = "white_mescla"
	}
	if containsAny(t, "colorida", "cores", "preta", "azul", "vermelha", "amarela", "verde", "rosa", "lilas", "bordo", "marinho", "bege", "pink") {
		if u.ColorKind == "" {
			u.ColorKind = "colors"
		}
	}

	// material (simplificado)
	if containsAny(t, "poliester", "poliéster", "poly") {
		u.Material = "poly"
	}
	if containsAny(t, "algodao", "algodão", "cotton") {
		u.Material = "cotton"
	}
	if containsAny(t, "viscolycra", "viscolicra", "baby", "babylook", "baby look") {
		u.Material = "viscolycra"
	}

	// Quantidade: tenta grade primeiro, depois número único
	grid := parseSizeGrid(t)
	if len(grid) > 0 {
		u.SizeGrid = grid
		u.QtyTotal = sumGrid(grid)
		u.HasQuoteIntent = true
	} else if qty := parseFirstQty(t); qty > 0 {
		u.QtyTotal = qty
		u.HasQuoteIntent = true
	}

	return u
}

// --- parsing helpers ---

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))

	repl := strings.NewReplacer(
		"á", "a", "à", "a", "ã", "a", "â", "a",
		"é", "e", "ê", "e",
		"í", "i",
		"ó", "o", "ô", "o", "õ", "o",
		"ú", "u",
		"ç", "c",
	)
	s = repl.Replace(s)

	return strings.Join(strings.Fields(s), " ")
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

var (
	// captura pares quantidade+tamanho: "5 p", "7m", "3 gg", "2xg", "1 pp"
	reSizePair = regexp.MustCompile(`(?i)(\d+)\s*(pp|p|m|g|gg|xg)\b`)
	// número sozinho (primeiro número) como fallback
	reFirstNum = regexp.MustCompile(`\b(\d{1,4})\b`)
)

func parseSizeGrid(s string) map[string]int {
	matches := reSizePair.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return nil
	}

	grid := map[string]int{}
	for _, m := range matches {
		n, _ := strconv.Atoi(m[1])
		if n <= 0 {
			continue
		}
		size := strings.ToUpper(m[2])
		grid[size] += n
	}

	return grid
}

func parseFirstQty(s string) int {
	m := reFirstNum.FindStringSubmatch(s)
	if len(m) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	if n <= 0 {
		return 0
	}
	if n > 5000 {
		return 0
	}
	return n
}

var gridOrder = map[string]int{
	"PP": 0,
	"P":  1,
	"M":  2,
	"G":  3,
	"GG": 4,
	"XG": 5,
}

// PrettyGrid para responder “Entendi: P=5, M=7... total 20”
func PrettyGrid(g map[string]int) string {
	if len(g) == 0 {
		return ""
	}

	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}

	sort.Slice(keys, func(i, j int) bool {
		oi, ok := gridOrder[keys[i]]
		if !ok {
			oi = 99
		}
		oj, ok := gridOrder[keys[j]]
		if !ok {
			oj = 99
		}
		return oi < oj
	})

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(strconv.Itoa(g[k]))
	}

	return b.String()
}
