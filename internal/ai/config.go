package ai

import (
	"encoding/json"
	"fmt"
	"os"
)

type BusinessConfig struct {
	StoreName string `json:"store_name"`
	Currency  string `json:"currency"`

	// Mantém como RawMessage pra você evoluir sem quebrar structs.
	Catalog  json.RawMessage `json:"catalog,omitempty"`
	Printing json.RawMessage `json:"printing"`

	Rules []string `json:"rules,omitempty"`

	Products json.RawMessage `json:"products,omitempty"`
}

func LoadBusinessConfig(path string) (*BusinessConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	dec := json.NewDecoder(f)

	var cfg BusinessConfig
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode business config: %w", err)
	}

	// garante que não tem lixo depois do JSON (ex.: dois objetos colados)
	if dec.More() {
		return nil, fmt.Errorf("decode business config: extra data after JSON object")
	}

	return &cfg, nil
}
