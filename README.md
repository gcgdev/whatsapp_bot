# WhatsApp Bot Estamparia

Bot de atendimento para WhatsApp focado em orcamento de camisetas personalizadas, com regras deterministicas e fallback de IA quando necessario.

## Funcionalidades
- Resposta automatica para atendimento inicial
- Interpretacao de intencao (NLU simples)
- Orcamento por regras de negocio (sem depender da IA)
- Fallback de IA (Gemini) para casos fora das regras
- Modo de silencio apos intervencao humana
- Anti-spam basico
- Simulacao de digitacao e controle de repeticao

## Stack
- Go 1.25+
- Whatsmeow
- Gemini API
- SQLite

## Estrutura
- `cmd/bot/main.go`: bootstrap e fluxo principal
- `internal/quote`: motor de orcamento
- `internal/nlu`: parser/estado de conversa
- `internal/policy`: blacklist, anti-spam e silencio
- `internal/catalog/business_rules.json`: regras de negocio
- `configs/blacklist.json`: blacklist versionada (sanitizada)
- `data/`: bancos locais/sessao (nao versionado)

## Setup rapido
1. Configure variaveis de ambiente:
   - Copie `.env.example` para `.env`
   - Preencha `GEMINI_API_KEY`
2. (Opcional) Use arquivos locais sensiveis nao versionados:
   - `configs/blacklist.local.json`
   - `internal/catalog/business_rules.local.json`
3. Execute:

```bash
go mod tidy
go run ./cmd/bot
```

Para build no Windows:

```bash
go build -o bot.exe ./cmd/bot
```

## Variaveis de ambiente
- `GEMINI_API_KEY` (obrigatoria)
- `GEMINI_MODEL` (opcional, default `gemini-2.0-flash`)
- `BLACKLIST_PATH` (opcional)
- `BUSINESS_RULES_PATH` (opcional)

## Politica de seguranca e privacidade
Arquivos sensiveis estao protegidos por `.gitignore` e nao devem ser versionados:
- `.env`
- `data/*.db`, `data/*.db-shm`, `data/*.db-wal`
- `configs/blacklist.local.json`
- `internal/catalog/business_rules.local.json`
- artefatos de build (`*.exe`, `dist/`, `bin/`)

Boas praticas:
- Nunca commitar chaves de API
- Nunca commitar sessoes ou historico de conversa
- Manter `configs/blacklist.json` sem dados pessoais
- Usar `configs/blacklist.example.json` como modelo

## Backup operacional
Exemplo em PowerShell:

```powershell
$ts = Get-Date -Format 'yyyyMMdd-HHmmss'
$dest = "..\\backups\\whats-bot-estamparia_backup_$ts"
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item -Path * -Destination $dest -Recurse -Force
Compress-Archive -Path "$dest\\*" -DestinationPath "$dest.zip" -CompressionLevel Optimal
```

## Fluxo profissional para GitHub
```bash
git init
git add .
git commit -m "chore: sanitize sensitive data and prepare repository"
git branch -M main
git remote add origin <URL_DO_REPOSITORIO>
git push -u origin main
```

## Observacoes
- Na primeira execucao, o QR Code de autenticacao do WhatsApp sera exibido no terminal.
- Se houver atendimento manual, o bot entra em silencio temporario para evitar conflito de respostas.
