package policy

import (
	"encoding/json"
	"os"
	"sync"
)

type Blacklist struct {
	mu   sync.RWMutex
	set  map[string]struct{} // chave = chatJID string (ex: "551199999999@s.whatsapp.net" ou "12345-678@g.us")
	path string
}

func LoadBlacklist(path string) (*Blacklist, error) {
	b := &Blacklist{
		set:  make(map[string]struct{}),
		path: path,
	}
	if err := b.Reload(); err != nil {
		// Se não existir, cria um vazio (melhor que quebrar o bot)
		if os.IsNotExist(err) {
			_ = os.WriteFile(path, []byte(`{"jids":[]}`), 0o644)
			return b, nil
		}
		return nil, err
	}
	return b, nil
}

func (b *Blacklist) Reload() error {
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return err
	}
	var payload struct {
		JIDs []string `json:"jids"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}

	next := make(map[string]struct{}, len(payload.JIDs))
	for _, jid := range payload.JIDs {
		if jid == "" {
			continue
		}
		next[jid] = struct{}{}
	}

	b.mu.Lock()
	b.set = next
	b.mu.Unlock()
	return nil
}

func (b *Blacklist) Has(chatJID string) bool {
	b.mu.RLock()
	_, ok := b.set[chatJID]
	b.mu.RUnlock()
	return ok
}
