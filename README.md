# WhatsApp Printing Service Bot

A WhatsApp customer service bot built for **custom apparel and printing businesses**, focused on **quotation automation for personalized t-shirts**.
It combines **deterministic business rules** for pricing and flow control with **AI fallback** for cases that fall outside predefined rules.

## Features

* Automated replies for initial customer support
* Intent detection with lightweight NLU
* Rule-based quotation engine independent from AI
* AI fallback using Gemini for out-of-scope requests
* Silent mode after human intervention
* Basic anti-spam protection
* Typing simulation and duplicate-response control

## Tech Stack

* Go 1.25+
* Whatsmeow
* Gemini API
* SQLite

## Project Structure

```text
cmd/bot/main.go                       # Bootstrap and main application flow
internal/quote/                       # Quotation engine
internal/nlu/                         # Intent parsing and conversation state
internal/policy/                      # Blacklist, anti-spam, and silence rules
internal/catalog/business_rules.json  # Business rules
configs/blacklist.json                # Versioned and sanitized blacklist
data/                                 # Local databases and session files (not versioned)
```

## Quick Start

### 1. Configure environment variables

Copy `.env.example` to `.env` and fill in the required values:

```bash
cp .env.example .env
```

Required:

* `GEMINI_API_KEY`

Optional local sensitive files that should remain unversioned:

* `configs/blacklist.local.json`
* `internal/catalog/business_rules.local.json`

### 2. Install dependencies

```bash
go mod tidy
```

### 3. Run the bot

```bash
go run ./cmd/bot
```

### 4. Build for Windows

```bash
go build -o bot.exe ./cmd/bot
```

## Environment Variables

| Variable              | Required | Description                                     |
| --------------------- | -------: | ----------------------------------------------- |
| `GEMINI_API_KEY`      |      Yes | Gemini API key                                  |
| `GEMINI_MODEL`        |       No | Gemini model name (default: `gemini-2.0-flash`) |
| `BLACKLIST_PATH`      |       No | Custom blacklist file path                      |
| `BUSINESS_RULES_PATH` |       No | Custom business rules file path                 |

## Security and Privacy

Sensitive files are protected by `.gitignore` and must **never** be committed:

* `.env`
* `data/*.db`
* `data/*.db-shm`
* `data/*.db-wal`
* `configs/blacklist.local.json`
* `internal/catalog/business_rules.local.json`
* Build artifacts (`*.exe`, `dist/`, `bin/`)

### Best Practices

* Never commit API keys
* Never commit sessions or conversation history
* Keep `configs/blacklist.json` free from personal data
* Use `configs/blacklist.example.json` as a template

## Operational Backup

Example in PowerShell:

```powershell
$ts = Get-Date -Format 'yyyyMMdd-HHmmss'
$dest = "..\backups\whats-bot-estamparia_backup_$ts"
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item -Path * -Destination $dest -Recurse -Force
Compress-Archive -Path "$dest\*" -DestinationPath "$dest.zip" -CompressionLevel Optimal
```

## Recommended GitHub Workflow

```bash
git init
git add .
git commit -m "chore: sanitize sensitive data and prepare repository"
git branch -M main
git remote add origin <REPOSITORY_URL>
git push -u origin main
```

## Notes

* On the first run, the WhatsApp authentication QR code will be displayed in the terminal.
* If a human agent takes over the conversation, the bot temporarily enters silent mode to avoid response conflicts.

---

# Bot de WhatsApp para Estamparia

Bot de atendimento para WhatsApp desenvolvido para **estamparias e negócios de camisetas personalizadas**, com foco em **automação de orçamentos**.
O projeto combina **regras determinísticas de negócio** para precificação e controle de fluxo com **fallback de IA** para casos fora das regras definidas.

## Funcionalidades

* Resposta automatizada para atendimento inicial
* Interpretação de intenção com NLU simples
* Motor de orçamento baseado em regras de negócio, sem depender da IA
* Fallback de IA com Gemini para casos fora do escopo
* Modo silencioso após intervenção humana
* Proteção básica contra spam
* Simulação de digitação e controle de repetição de respostas

## Stack

* Go 1.25+
* Whatsmeow
* Gemini API
* SQLite

## Estrutura do Projeto

```text
cmd/bot/main.go                       # Bootstrap e fluxo principal
internal/quote/                       # Motor de orçamento
internal/nlu/                         # Parser de intenção e estado da conversa
internal/policy/                      # Blacklist, anti-spam e regras de silêncio
internal/catalog/business_rules.json  # Regras de negócio
configs/blacklist.json                # Blacklist versionada e sanitizada
data/                                 # Bancos locais e arquivos de sessão (não versionados)
```

## Setup Rápido

### 1. Configure as variáveis de ambiente

Copie `.env.example` para `.env` e preencha os valores necessários:

```bash
cp .env.example .env
```

Obrigatório:

* `GEMINI_API_KEY`

Arquivos locais sensíveis opcionais que não devem ser versionados:

* `configs/blacklist.local.json`
* `internal/catalog/business_rules.local.json`

### 2. Instale as dependências

```bash
go mod tidy
```

### 3. Execute o bot

```bash
go run ./cmd/bot
```

### 4. Build para Windows

```bash
go build -o bot.exe ./cmd/bot
```

## Variáveis de Ambiente

| Variável              | Obrigatória | Descrição                                              |
| --------------------- | ----------: | ------------------------------------------------------ |
| `GEMINI_API_KEY`      |         Sim | Chave da API Gemini                                    |
| `GEMINI_MODEL`        |         Não | Modelo Gemini a ser usado (padrão: `gemini-2.0-flash`) |
| `BLACKLIST_PATH`      |         Não | Caminho customizado para blacklist                     |
| `BUSINESS_RULES_PATH` |         Não | Caminho customizado para regras de negócio             |

## Segurança e Privacidade

Arquivos sensíveis são protegidos pelo `.gitignore` e **nunca** devem ser commitados:

* `.env`
* `data/*.db`
* `data/*.db-shm`
* `data/*.db-wal`
* `configs/blacklist.local.json`
* `internal/catalog/business_rules.local.json`
* Artefatos de build (`*.exe`, `dist/`, `bin/`)

### Boas Práticas

* Nunca commitar chaves de API
* Nunca commitar sessões ou histórico de conversa
* Manter `configs/blacklist.json` sem dados pessoais
* Usar `configs/blacklist.example.json` como modelo

## Backup Operacional

Exemplo em PowerShell:

```powershell
$ts = Get-Date -Format 'yyyyMMdd-HHmmss'
$dest = "..\backups\whats-bot-estamparia_backup_$ts"
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item -Path * -Destination $dest -Recurse -Force
Compress-Archive -Path "$dest\*" -DestinationPath "$dest.zip" -CompressionLevel Optimal
```

## Fluxo Recomendado para GitHub

```bash
git init
git add .
git commit -m "chore: sanitize sensitive data and prepare repository"
git branch -M main
git remote add origin <URL_DO_REPOSITORIO>
git push -u origin main
```

## Observações

* Na primeira execução, o QR Code de autenticação do WhatsApp será exibido no terminal.
* Se houver atendimento manual, o bot entra temporariamente em modo silencioso para evitar conflito de respostas.
