package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"github.com/mdp/qrterminal/v3"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"

	"whats-bot-estamparia/internal/ai"
	"whats-bot-estamparia/internal/nlu"
	"whats-bot-estamparia/internal/policy"
	"whats-bot-estamparia/internal/quote"
	"whats-bot-estamparia/internal/store"
	"whats-bot-estamparia/internal/util"
)

const (
	silenceDuration = 60 * time.Minute
	historyMax      = 5

	stateTTL        = 6 * time.Hour
	stateGCEvery    = 10 * time.Minute
	seenCacheSize   = 200
	replyRepeatTTL  = 5 * time.Minute
	aiFailThreshold = 3
	aiCooldown      = 10 * time.Minute

	inboundActiveWindow = 10 * time.Minute
	globalSendGap       = 4 * time.Second
)

type App struct {
	gemini   *ai.GeminiClient
	business *ai.BusinessConfig
	db       *sql.DB
	client   *whatsmeow.Client

	blacklist *policy.Blacklist
	silence   *policy.SilenceStore
	antiSpam  *policy.AntiSpam
	engine    *quote.EngineConfig

	chatNLU     *sync.Map // chatJID -> *chatEntry
	histories   *sync.Map // chatJID -> *histEntry
	seenIDs     *sync.Map // chatJID -> *idCache
	lastInbound *sync.Map // chatJID -> time.Time
	sendLocks   *sync.Map // chatJID -> *sync.Mutex
	lastReply   *sync.Map // chatJID -> *replyEntry
	aiFails     *sync.Map // chatJID -> *aiFailEntry
	safety      *safetyStats

	sendGlobalMu   sync.Mutex
	lastGlobalSend time.Time

	HasPerShirtVariation *bool
	DesignCountHint      *int

	qrMu     sync.Mutex
	qrCancel context.CancelFunc
}

type chatEntry struct {
	st   *nlu.ChatState
	last time.Time
}

type histEntry struct {
	h    *util.History
	last time.Time
}

type idCache struct {
	mu    sync.Mutex
	max   int
	order []string
	set   map[string]struct{}
}

type replyEntry struct {
	text string
	at   time.Time
}

type aiFailEntry struct {
	mu       sync.Mutex
	count    int
	cooldown time.Time
}

type safetyStats struct {
	mu     sync.Mutex
	counts map[string]int
}

type aiReplyEnvelope struct {
	Intent        string `json:"intent"`
	Question      string `json:"question"`
	SafeText      string `json:"safe_text"`
	MentionsPrice bool   `json:"mentions_price"`
}

var pricePattern = regexp.MustCompile(`(?i)(r\$\s*\d|\b\d+[.,]\d{2}\b|\b\d+\s*(reais|real)\b)`)

func newIDCache(max int) *idCache {
	return &idCache{
		max: max,
		set: make(map[string]struct{}, max),
	}
}

func (c *idCache) Seen(id string) bool {
	if id == "" {
		return false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.set[id]; ok {
		return true
	}

	c.set[id] = struct{}{}
	c.order = append(c.order, id)

	if len(c.order) > c.max {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.set, old)
	}

	return false
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	setupGracefulShutdown(cancel)

	root, _ := os.Getwd()

	// Separa DB do app (logs/silence) do DB do whatsmeow (sessÃ£o)
	appDBPath := filepath.Join(root, "data", "app.db")
	wmDBPath := filepath.Join(root, "data", "whatsmeow.db")
	rand.Seed(time.Now().UnixNano())

	blPath := resolveConfigPath(
		"BLACKLIST_PATH",
		filepath.Join(root, "configs", "blacklist.local.json"),
		filepath.Join(root, "configs", "blacklist.json"),
	)
	businessRulesPath := resolveConfigPath(
		"BUSINESS_RULES_PATH",
		filepath.Join(root, "internal", "catalog", "business_rules.local.json"),
		filepath.Join(root, "internal", "catalog", "business_rules.json"),
	)

	db := mustOpenDB(appDBPath)
	defer db.Close()

	bl := mustLoadBlacklist(blPath)

	client := mustSetupWhatsmeowClient(ctx, wmDBPath)

	app := mustBuildApp(db, client, bl, businessRulesPath)

	client.AddEventHandler(app.onEvent)

	go app.connectLoop(ctx)
	go app.runAntiSpamGC(ctx)
	go app.runStateGC(ctx)

	<-ctx.Done()
	client.Disconnect()

	log.Println("bot encerrado.")
}

func setupGracefulShutdown(cancel context.CancelFunc) {
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	go func() {
		s := <-sig
		log.Printf("sinal recebido: %v, encerrando...", s)
		cancel()
	}()
}

func resolveConfigPath(envKey, localPath, fallbackPath string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v
		}
		log.Printf("%s=%s nao encontrado, usando fallback", envKey, v)
	}
	if _, err := os.Stat(localPath); err == nil {
		return localPath
	}
	return fallbackPath
}

func mustOpenDB(path string) *sql.DB {
	db, err := store.OpenSQLite(path)
	if err != nil {
		log.Fatalf("sqlite open: %v", err)
	}

	if err := store.Migrate(db); err != nil {
		log.Fatalf("sqlite migrate: %v", err)
	}

	return db
}

func mustLoadBlacklist(path string) *policy.Blacklist {
	bl, err := policy.LoadBlacklist(path)
	if err != nil {
		log.Fatalf("blacklist load: %v", err)
	}
	return bl
}

func mustSetupWhatsmeowClient(ctx context.Context, dbPath string) *whatsmeow.Client {
	dsn := fmt.Sprintf(
		"file:%s?_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
		dbPath,
	)

	// ctx aqui pode ser o mesmo do app (ok). NÃ£o sobrescrevemos ctx em lugar nenhum.
	container, err := sqlstore.New(ctx, "sqlite", dsn, waLog.Noop)
	if err != nil {
		log.Fatalf("whatsmeow sqlstore: %v", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		log.Fatalf("get device: %v", err)
	}

	return whatsmeow.NewClient(deviceStore, nil)
}

func mustBuildApp(db *sql.DB, client *whatsmeow.Client, bl *policy.Blacklist, businessRulesPath string) *App {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		log.Fatal("GEMINI_API_KEY nÃ£o setada.")
	}

	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = "gemini-2.0-flash"
	}
	geminiClient := ai.NewGeminiClient(apiKey, model)

	businessConfig, err := ai.LoadBusinessConfig(businessRulesPath)
	if err != nil {
		log.Fatal("erro ao carregar business_rules:", err)
	}

	engineCfg, err := quote.LoadEngineConfigFromBusinessRules(businessRulesPath)
	if err != nil {
		log.Fatal("erro ao carregar engine:", err)
	}

	return &App{
		db:        db,
		client:    client,
		blacklist: bl,
		silence:   policy.NewSilenceStore(db),
		antiSpam:  policy.NewAntiSpam(1*time.Second, 10, 5*time.Minute),
		gemini:    geminiClient,
		business:  businessConfig,
		engine:    engineCfg,

		chatNLU:     &sync.Map{},
		histories:   &sync.Map{},
		seenIDs:     &sync.Map{},
		lastInbound: &sync.Map{},
		sendLocks:   &sync.Map{},
		lastReply:   &sync.Map{},
		aiFails:     &sync.Map{},
		safety:      newSafetyStats(),
	}
}

func (a *App) runAntiSpamGC(ctx context.Context) {
	t := time.NewTicker(1 * time.Minute)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.antiSpam.GC(time.Now())
		}
	}
}

func (a *App) runStateGC(ctx context.Context) {
	t := time.NewTicker(stateGCEvery)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cutoff := time.Now().Add(-stateTTL)

			a.chatNLU.Range(func(k, v any) bool {
				if v.(*chatEntry).last.Before(cutoff) {
					a.chatNLU.Delete(k)
					// se nÃ£o tem mais estado, geralmente nÃ£o faz sentido manter cache de IDs
					a.seenIDs.Delete(k)
					a.lastInbound.Delete(k)
					a.lastReply.Delete(k)
					a.aiFails.Delete(k)
				}
				return true
			})

			a.histories.Range(func(k, v any) bool {
				if v.(*histEntry).last.Before(cutoff) {
					a.histories.Delete(k)
				}
				return true
			})
		}
	}
}

func (a *App) getChatState(chatJID string) *nlu.ChatState {
	now := time.Now()

	if v, ok := a.chatNLU.Load(chatJID); ok {
		e := v.(*chatEntry)
		e.last = now
		return e.st
	}

	e := &chatEntry{st: &nlu.ChatState{}, last: now}
	actual, _ := a.chatNLU.LoadOrStore(chatJID, e)
	ae := actual.(*chatEntry)
	ae.last = now
	return ae.st
}

func (a *App) getHistory(chatJID string) *util.History {
	now := time.Now()

	if v, ok := a.histories.Load(chatJID); ok {
		e := v.(*histEntry)
		e.last = now
		return e.h
	}

	e := &histEntry{h: util.NewHistory(historyMax), last: now}
	actual, _ := a.histories.LoadOrStore(chatJID, e)
	ae := actual.(*histEntry)
	ae.last = now
	return ae.h
}

func (a *App) isDuplicate(chatJID, msgID string) bool {
	v, ok := a.seenIDs.Load(chatJID)
	if !ok {
		c := newIDCache(seenCacheSize)
		actual, _ := a.seenIDs.LoadOrStore(chatJID, c)
		v = actual
	}
	return v.(*idCache).Seen(msgID)
}

func (a *App) connectLoop(ctx context.Context) {
	backoff := time.Second

	for ctx.Err() == nil {
		if a.client.IsConnected() {
			util.SleepCtx(ctx, 2*time.Second)
			continue
		}

		log.Println("conectando no WhatsApp...")

		qrChan, err := a.client.GetQRChannel(ctx)
		if err != nil {
			log.Printf("GetQRChannel aviso: %v", err)
			qrChan = nil
		}

		if err := a.client.Connect(); err != nil {
			log.Printf("connect error: %v", err)
			util.SleepCtx(ctx, backoff)

			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}

		if qrChan != nil {
			a.startQRHandler(ctx, qrChan)
		}

		backoff = time.Second
		log.Println("conectado.")
	}
}

func (a *App) startQRHandler(parent context.Context, qrChan <-chan whatsmeow.QRChannelItem) {
	a.qrMu.Lock()
	defer a.qrMu.Unlock()

	if a.qrCancel != nil {
		a.qrCancel()
		a.qrCancel = nil
	}

	ctx, cancel := context.WithCancel(parent)
	a.qrCancel = cancel

	go func() {
		defer cancel()

		for {
			select {
			case <-ctx.Done():
				return
			case evt, ok := <-qrChan:
				if !ok {
					return
				}
				switch evt.Event {
				case "code":
					log.Println("Escaneie o QR abaixo no WhatsApp (Aparelhos Conectados):")
					qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				case "success":
					log.Println("âœ… QR escaneado! SessÃ£o salva.")
				case "timeout":
					log.Println("â³ QR expirou. Reconectando...")
					a.client.Disconnect()
				default:
					log.Printf("QR event: %s", evt.Event)
				}
			}
		}
	}()
}

func (a *App) onEvent(evt interface{}) {
	switch v := evt.(type) {
	case *events.Message:
		a.handleMessage(v)

	case *events.Disconnected:
		log.Println("desconectado...")

	case *events.LoggedOut:
		log.Println("sessÃ£o invÃ¡lida (precisa QR)")
	}
}

func (a *App) handleMessage(ev *events.Message) {
	ctx := context.Background()

	if ev.Message == nil {
		return
	}
	if ev.SourceWebMsg != nil {
		return
	}

	chatJID := ev.Info.Chat.String()
	senderJID := ev.Info.Sender.String()

	// IdempotÃªncia
	if a.isDuplicate(chatJID, ev.Info.ID) {
		return
	}

	// SeguranÃ§a
	if a.blacklist.Has(chatJID) || a.blacklist.Has(senderJID) {
		return
	}

	text := extractText(ev.Message)

	// log sempre (mesmo vazio ajuda debug)
	logIncomingMessage(a.db, ev, chatJID, senderJID, text)

	// IntervenÃ§Ã£o humana
	if ev.Info.IsFromMe {
		_ = a.silence.SetSilence(ctx, chatJID, silenceDuration)
		return
	}

	if text == "" {
		return
	}

	msgAt := normalizeInboundTimestamp(ev.Info.Timestamp)
	if !isRecentInboundEvent(msgAt, inboundActiveWindow) {
		a.incSafety("blocked_old_inbound", chatJID)
		return
	}
	a.lastInbound.Store(chatJID, msgAt)

	a.getHistory(chatJID).Add("Cliente: " + text)

	// Filtros de runtime
	if a.isSilenced(ctx, chatJID) {
		return
	}

	if !a.isAllowedBySpam(chatJID, senderJID) {
		return
	}

	if isFabricIntent(text) {
		reply := "Temos sim ðŸ™‚ Que cor e tecido vocÃª queria? E quantos kg?"
		a.sendReply(ctx, ev.Info.Chat, reply)
		return
	}

	// Estado
	st := a.getChatState(chatJID)
	if st.IsStale(2 * time.Hour) {
		st.Reset()
	}

	before := st.Snapshot()
	draftVal := st.Apply(text)
	draft := &draftVal

	u := nlu.ParseUpdate(text)
	if !shouldProcessDraft(before, u, draft) {
		if before.HasQuoteIntent && u.HasQuoteIntent && !isLowSignalText(text) {
			a.fallbackAI(ctx, ev, *draft)
		}
		return
	}

	a.processDraft(ctx, ev, draft)
}

func (a *App) processDraft(ctx context.Context, ev *events.Message, draft *nlu.Draft) {
	if len(draft.SizeGrid) > 0 && draft.Method == nlu.MethodUnknown {
		reply := fmt.Sprintf(
			"Fechou! Peguei: %s (total %d).\nVai ser DTF ou sublimação?",
			nlu.PrettyGrid(draft.SizeGrid),
			draft.QtyTotal,
		)
		a.sendReply(ctx, ev.Info.Chat, reply)
		return
	}

	if draft.QtyTotal >= 9 && draft.QtyTotal <= 10 {
		reply := "Acima de 10 peças entra num custo melhor. Quer que eu calcule pra você?"
		a.sendReply(ctx, ev.Info.Chat, reply)
		return
	}

	if !draft.IsReadyForQuote() {
		qs := draft.MissingQuestions()
		if len(qs) > 0 {
			reply := "Beleza.\n- " + strings.Join(qs, "\n- ")
			a.sendReply(ctx, ev.Info.Chat, reply)
		}
		return
	}

	req, extra, ok := quote.MapDraftToRequest(*draft)
	if !ok {
		a.sendReply(ctx, ev.Info.Chat, "Vou confirmar com a confecção.")
		return
	}

	res, _ := a.engine.QuoteEngine.Quote(req)
	if res.Ready {
		reply := fmt.Sprintf(
			"Pra %d peças: R$%.2f cada (total R$%.2f)\n%s\n\nQuer fechar?",
			res.Qty, res.UnitPrice, res.Total, extra,
		)
		a.sendQuoteReply(ctx, ev.Info.Chat, reply)
		return
	}

	a.fallbackAI(ctx, ev, *draft)
}

func (a *App) fallbackAI(ctx context.Context, ev *events.Message, draft nlu.Draft) {
	chatJID := ev.Info.Chat.String()
	if a.isAICircuitOpen(chatJID) {
		a.incSafety("ai_breaker_open", chatJID)
		a.sendReply(ctx, ev.Info.Chat, a.safeFallbackFromDraft(draft))
		return
	}

	h := a.getHistory(ev.Info.Chat.String())
	system := ai.BuildSystemPrompt(a.business) + "\n\n" +
		draftContextPrompt(draft) + "\n" +
		"Retorne APENAS JSON valido com os campos: intent, question, safe_text, mentions_price.\n" +
		"intent deve ser ask_question ou answer.\n" +
		"safe_text deve ser curto e sem valores inventados.\n" +
		"mentions_price deve ser true se houver qualquer preco, valor ou moeda."

	raw, err := a.gemini.GenerateText(ctx, system, h.Snapshot())
	if err != nil {
		log.Println("erro gemini:", err)
		if ai.IsStatusCode(err, 404) {
			a.openAICircuit(chatJID, 30*time.Minute, "ai_http_404")
		} else {
			a.registerAIFailure(chatJID, "ai_http_error")
		}
		a.sendReply(ctx, ev.Info.Chat, a.safeFallbackFromDraft(draft))
		return
	}

	env, err := parseAIReplyEnvelope(raw)
	if err != nil {
		a.registerAIFailure(chatJID, "ai_invalid_json")
		a.sendReply(ctx, ev.Info.Chat, a.safeFallbackFromDraft(draft))
		return
	}

	reply := strings.TrimSpace(env.SafeText)
	if reply == "" {
		reply = strings.TrimSpace(env.Question)
	}
	if reply == "" {
		a.registerAIFailure(chatJID, "ai_empty_text")
		a.sendReply(ctx, ev.Info.Chat, a.safeFallbackFromDraft(draft))
		return
	}

	if env.MentionsPrice || hasPricePattern(reply) {
		a.registerAIFailure(chatJID, "blocked_price_pattern")
		a.sendReply(ctx, ev.Info.Chat, "Posso confirmar certinho com a confecção.")
		return
	}

	a.clearAIFailures(chatJID)
	a.sendReply(ctx, ev.Info.Chat, reply)
}

func (a *App) isSilenced(ctx context.Context, chatJID string) bool {
	s, until, err := a.silence.IsSilenced(ctx, chatJID)
	if err != nil {
		log.Printf("silence err: %v", err)
		return true
	}
	if s {
		log.Printf("chat %s em silÃªncio atÃ© %s", chatJID, until.Format(time.RFC3339))
	}
	return s
}

func (a *App) isAllowedBySpam(chatJID, senderJID string) bool {
	now := time.Now()

	okChat, untilChat := a.antiSpam.Observe("chat:"+chatJID, now)
	if !okChat {
		log.Printf("anti-spam chat: %s bloqueado atÃ© %s", chatJID, untilChat.Format(time.RFC3339))
		return false
	}

	okSender, untilSender := a.antiSpam.Observe("sender:"+senderJID, now)
	if !okSender {
		log.Printf("anti-spam sender: %s bloqueado atÃ© %s", senderJID, untilSender.Format(time.RFC3339))
		return false
	}

	return true
}

func logIncomingMessage(db *sql.DB, ev *events.Message, chat, sender, text string) {
	if text == "" {
		return
	}

	dir := "in"
	if ev.Info.IsFromMe {
		dir = "out"
	}

	// Mantive exatamente como vocÃª tinha (sem supor retorno de erro)
	store.LogMessage(db, chat, sender, dir, text, time.Now())
}

func extractText(msg *waE2E.Message) string {
	switch {
	case msg == nil:
		return ""

	case msg.Conversation != nil:
		return strings.TrimSpace(*msg.Conversation)

	case msg.ExtendedTextMessage != nil && msg.ExtendedTextMessage.Text != nil:
		return strings.TrimSpace(*msg.ExtendedTextMessage.Text)
	}

	return ""
}

func (a *App) sendReply(ctx context.Context, chat types.JID, text string) {
	a.sendReplyWithPolicy(ctx, chat, text, false)
}

func (a *App) sendQuoteReply(ctx context.Context, chat types.JID, text string) {
	a.sendReplyWithPolicy(ctx, chat, text, true)
}

func (a *App) sendReplyWithPolicy(ctx context.Context, chat types.JID, text string, allowPrice bool) {
	chatJID := chat.String()
	if !allowPrice && hasPricePattern(text) {
		a.incSafety("blocked_price_pattern", chatJID)
		text = "Posso confirmar certinho com a confecção."
	}

	unlock := a.lockSend(chatJID)
	defer unlock()

	if !a.hasRecentInbound(chatJID, inboundActiveWindow) {
		a.incSafety("blocked_no_recent_inbound", chatJID)
		return
	}

	if !a.allowReply(chatJID, text) {
		return
	}
	a.sendWithTyping(ctx, chat, text)
	if strings.TrimSpace(text) == "" {
		return
	}
	a.getHistory(chatJID).Add("Loja: " + text)
}

func (a *App) sendWithTyping(ctx context.Context, chat types.JID, text string) {
	if text == "" {
		return
	}

	chatJID := chat.String()

	// Se o chat jÃ¡ estÃ¡ em silÃªncio, nÃ£o envia nada.
	if silenced, _, err := a.silence.IsSilenced(ctx, chatJID); err != nil || silenced {
		a.incSafety("blocked_silence", chatJID)
		return
	}

	if !a.waitGlobalSendGap(ctx) {
		a.incSafety("blocked_global_send_gap", chatJID)
		return
	}

	_ = a.client.SendChatPresence(ctx, chat, types.ChatPresenceComposing, types.ChatPresenceMediaText)

	util.SleepCtx(ctx, util.HumanDelay(text))
	util.SleepCtx(ctx, 150*time.Millisecond)

	// Re-checa o silÃªncio DE NOVO (pega o caso â€œvocÃª falou no meio do delayâ€)
	if silenced, _, err := a.silence.IsSilenced(ctx, chatJID); err != nil || silenced {
		a.incSafety("blocked_silence", chatJID)
		_ = a.client.SendChatPresence(ctx, chat, types.ChatPresencePaused, types.ChatPresenceMediaText)
		return
	}

	_ = a.client.SendChatPresence(ctx, chat, types.ChatPresencePaused, types.ChatPresenceMediaText)

	_, err := a.client.SendMessage(ctx, chat, &waE2E.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		log.Printf("send err: %v", err)
	}
}

func draftContextPrompt(d nlu.Draft) string {
	return fmt.Sprintf(
		"CONTEXTO DO ATENDIMENTO:\n- QtyTotal: %d\n- Metodo: %s\n- Papel: %s\n- Posicao: %s\n- Publico: %s\n- Cor: %s\n- Material: %s\n- Grade: %s\n- IntencaoOrcamento: %t\nUse esse contexto para responder de forma natural e coerente com o que ja foi dito.",
		d.QtyTotal,
		d.Method,
		d.Paper,
		d.Placement,
		d.Audience,
		d.ColorKind,
		d.Material,
		nlu.PrettyGrid(d.SizeGrid),
		d.HasQuoteIntent,
	)
}

func isLowSignalText(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	if t == "" {
		return true
	}
	low := map[string]struct{}{
		"ok": {}, "blz": {}, "beleza": {}, "valeu": {}, "obg": {}, "obrigado": {}, "obrigada": {},
		"oi": {}, "ola": {}, "olá": {}, "opa": {},
		"bom dia": {}, "boa tarde": {}, "boa noite": {}, "tudo bem": {},
		"show": {}, "certo": {}, "tá": {}, "ta": {}, "👍": {}, "👊": {},
	}
	_, found := low[t]
	return found
}

func (a *App) allowReply(chatJID, text string) bool {
	normalized := normalizeReplyText(text)
	if normalized == "" {
		a.incSafety("blocked_empty_reply", chatJID)
		return false
	}

	now := time.Now()
	if v, ok := a.lastReply.Load(chatJID); ok {
		prev := v.(*replyEntry)
		if prev.text == normalized && now.Sub(prev.at) <= replyRepeatTTL {
			a.incSafety("blocked_repeat", chatJID)
			return false
		}
	}

	a.lastReply.Store(chatJID, &replyEntry{text: normalized, at: now})
	return true
}

func normalizeReplyText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func hasPricePattern(s string) bool {
	return pricePattern.MatchString(s)
}

func parseAIReplyEnvelope(raw string) (aiReplyEnvelope, error) {
	var env aiReplyEnvelope
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return env, fmt.Errorf("empty ai payload")
	}
	if err := json.Unmarshal([]byte(raw), &env); err == nil {
		return env, nil
	}

	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return env, fmt.Errorf("no json object found")
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &env); err != nil {
		return env, err
	}
	return env, nil
}

func (a *App) isAICircuitOpen(chatJID string) bool {
	v, ok := a.aiFails.Load(chatJID)
	if !ok {
		return false
	}
	entry := v.(*aiFailEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return time.Now().Before(entry.cooldown)
}

func (a *App) openAICircuit(chatJID string, cooldown time.Duration, reason string) {
	now := time.Now()
	v, ok := a.aiFails.Load(chatJID)
	if !ok {
		entry := &aiFailEntry{cooldown: now.Add(cooldown)}
		a.aiFails.Store(chatJID, entry)
		a.incSafety(reason, chatJID)
		return
	}
	entry := v.(*aiFailEntry)
	entry.mu.Lock()
	entry.count = 0
	entry.cooldown = now.Add(cooldown)
	entry.mu.Unlock()
	a.incSafety(reason, chatJID)
}

func (a *App) registerAIFailure(chatJID, reason string) {
	now := time.Now()
	v, ok := a.aiFails.Load(chatJID)
	if !ok {
		entry := &aiFailEntry{count: 1}
		a.aiFails.Store(chatJID, entry)
		a.incSafety(reason, chatJID)
		return
	}
	entry := v.(*aiFailEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	entry.count++
	if entry.count >= aiFailThreshold {
		entry.cooldown = now.Add(aiCooldown)
		entry.count = 0
		a.incSafety("ai_breaker_tripped", chatJID)
	}
	a.incSafety(reason, chatJID)
}

func (a *App) clearAIFailures(chatJID string) {
	a.aiFails.Delete(chatJID)
}

func (a *App) safeFallbackFromDraft(draft nlu.Draft) string {
	qs := draft.MissingQuestions()
	if len(qs) > 0 {
		return "Pra te passar certinho:\n- " + strings.Join(qs, "\n- ")
	}
	return "Me confirma quantidade e método (DTF ou sublimação), por favor."
}

func newSafetyStats() *safetyStats {
	return &safetyStats{counts: make(map[string]int)}
}

func (a *App) incSafety(reason, chatJID string) {
	if a.safety == nil {
		return
	}
	count := a.safety.Inc(reason)
	log.Printf("safety_event reason=%s count=%d chat=%s", reason, count, chatJID)
}

func (s *safetyStats) Inc(reason string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[reason]++
	return s.counts[reason]
}

func shouldProcessDraft(before nlu.Draft, u nlu.Draft, after *nlu.Draft) bool {
	if !before.HasQuoteIntent && !u.HasQuoteIntent && !hasDraftSignal(u) {
		return false
	}
	return !sameDraft(before, *after)
}

func hasDraftSignal(d nlu.Draft) bool {
	return d.HasQuoteIntent ||
		d.QtyTotal > 0 ||
		len(d.SizeGrid) > 0 ||
		d.Method != nlu.MethodUnknown ||
		d.Paper != nlu.SizeUnknown ||
		d.Placement != nlu.PlaceUnknown ||
		d.Audience != "" ||
		d.ColorKind != "" ||
		d.Material != "" ||
		d.HasPerShirtVariation ||
		d.DesignCountHint > 0
}

func sameDraft(a, b nlu.Draft) bool {
	return a.QtyTotal == b.QtyTotal &&
		a.Method == b.Method &&
		a.Paper == b.Paper &&
		a.Placement == b.Placement &&
		a.Audience == b.Audience &&
		a.ColorKind == b.ColorKind &&
		a.Material == b.Material &&
		a.HasPerShirtVariation == b.HasPerShirtVariation &&
		a.DesignCountHint == b.DesignCountHint &&
		a.HasQuoteIntent == b.HasQuoteIntent &&
		reflect.DeepEqual(a.SizeGrid, b.SizeGrid)
}

func normalizeInboundTimestamp(ts time.Time) time.Time {
	now := time.Now()
	if ts.IsZero() {
		return now
	}
	if ts.After(now.Add(30 * time.Second)) {
		return now
	}
	return ts
}

func isRecentInboundEvent(ts time.Time, maxAge time.Duration) bool {
	if maxAge <= 0 {
		return true
	}
	return time.Since(ts) <= maxAge
}

func (a *App) hasRecentInbound(chatJID string, maxAge time.Duration) bool {
	if maxAge <= 0 {
		return true
	}
	v, ok := a.lastInbound.Load(chatJID)
	if !ok {
		return false
	}
	at, ok := v.(time.Time)
	if !ok || at.IsZero() {
		return false
	}
	return time.Since(at) <= maxAge
}

func (a *App) waitGlobalSendGap(ctx context.Context) bool {
	a.sendGlobalMu.Lock()
	defer a.sendGlobalMu.Unlock()

	wait := globalSendGap - time.Since(a.lastGlobalSend)
	if wait > 0 {
		util.SleepCtx(ctx, wait)
	}
	if ctx.Err() != nil {
		return false
	}
	a.lastGlobalSend = time.Now()
	return true
}

func (a *App) lockSend(chatJID string) func() {
	v, ok := a.sendLocks.Load(chatJID)
	if !ok {
		m := &sync.Mutex{}
		actual, _ := a.sendLocks.LoadOrStore(chatJID, m)
		v = actual
	}
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func isFabricIntent(text string) bool {
	t := strings.ToLower(text)

	keywords := []string{
		"malha",
		"viÃ©s", "vies",
		"punho",
		"gola",
		"tecido",
	}

	for _, k := range keywords {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}
