# Segurança

## Arquitetura

```
Host
 └── isolated-network (bridge 172.30.0.0/16)
      ├── lighthouse    (Squid, porta 3128)
      ├── guard   (binário Go)
      │    └── :8080  Guard: redação MITM de segredos
      └── alcatraz           (container da sandbox)
           ├── /workspace/projects/<nome>   <- projeto ativo, rw
           ├── /workspace/projects/<nome>   <- entradas de PROJECT_PATHS, rw
           └── http_proxy -> guard:8080
```

A sandbox **não tem rota para a internet**. Ela vive numa rede Docker `internal: true`. Seu único caminho de saída é o Guard, que limpa segredos dos corpos JSON, e depois o Lighthouse, que bloqueia domínios fora da whitelist. O Lighthouse é o único container com ponte para fora. Como a fronteira é aplicada na camada de rede, ela vale até contra código que tente ignorar o proxy. Veja [Camadas de segurança](#camadas-de-segurança) para detalhes.

## Domínios permitidos

`github.com`, `githubusercontent.com`, `npmjs.com`, `npmjs.org`, `archive.ubuntu.com`, `security.ubuntu.com`, `docs.aws.amazon.com`, `awscli.amazonaws.com`, `claude.ai`, `claude.com`, `claudecode.com`, `claudeusercontent.com`, `anthropic.com`, `openai.com`, `chatgpt.com`, `oaiusercontent.com`, `statsigapi.net`, `opencode.ai`, `models.dev` e, do Google, só os hosts do Gemini (`generativelanguage`, `cloudcode-pa`, `oauth2`, `www` e `aiplatform`, mais os regionais `*-aiplatform`, todos sob `googleapis.com`)

`storage.googleapis.com` e `sentry.io` ficam de fora de propósito: qualquer um cria um bucket ou um projeto no Sentry, então qualquer um dos dois serviria de caixa de coleta para dados roubados. Túneis HTTPS só são permitidos para a porta 443.

Mais o `ALCATRAZ_GITLAB_HOST`, mas só enquanto `ALCATRAZ_GIT_TOKEN_GITLAB` estiver definido (veja [Identidade git e tokens de repositório](configuration.md#identidade-git-e-tokens-de-repositório)).

O Lighthouse (Squid) também bloqueia explicitamente endpoints conhecidos de DNS-over-HTTPS, para impedir que ferramentas resolvam DNS por fora, além dos métodos `PUT`, `DELETE` e `PATCH` em requisições HTTP puras. Para adicionar um domínio, edite o `squid.d/00-base.conf` e refaça a imagem com `alcatraz build`, pois a lista fica embutida na imagem do Lighthouse.

## Camadas de segurança

| Camada        | Mecanismo                                                                             |
| ------------- | ------------------------------------------------------------------------------------- |
| Rede          | Sandbox numa rede Docker **somente interna**, sem rota de saída. Todo egresso forçado por Guard e Lighthouse (allowlist). DoH bloqueado |
| Sistema de arquivos | FS raiz `read_only: true`. Só o `/workspace` e alguns tmpfs são graváveis        |
| Usuário       | Roda como `uid 1000` (`alcatraz_runner`), `no-new-privileges: true`                   |
| Capabilities  | `cap_drop: ALL` e devolve apenas `CHOWN`, `SETUID`, `SETGID`, `KILL`                  |
| Syscalls      | Perfil seccomp que **nega por padrão**: só uma allowlist explícita passa. `ptrace`, `mount`, `BPF`, `io_uring`, `perf_event_open`, módulos de kernel, namespaces e afins são bloqueados |
| Recursos      | 1.5 CPUs, 4 GB de RAM, swap desligado, `pids_limit` 2048, timeout de 5 minutos por comando |

> **Como a fronteira de rede funciona.** A sandbox e o backend ficam numa rede Docker
> marcada como `internal: true`, que **não tem rota para a internet**. O Lighthouse é o
> único container ligado a uma segunda rede voltada para fora, então a *única* saída é
> sandbox → Guard (redação MITM) → Lighthouse (allowlist de domínios). O Lighthouse só
> aceita clientes do endereço fixo do Guard, então apontar uma ferramenta direto para o
> `lighthouse:3128` para pular a redação também é recusado. Ignorar o proxy com
> `curl --noproxy '*'` ou um socket TCP cru para um IP não tem para onde rotear e falha, e
> sockets de pacote crus são bloqueados por cima disso, já que o `NET_RAW` é removido. Isso
> é aplicado na **camada de rede**, não meramente por variáveis `http_proxy`, então vale até
> contra um processo que tente burlar o proxy de propósito.

## Como a sanitização do Guard funciona

O **Guard** é o proxy MITM. Ele intercepta todo corpo JSON de requisição que as ferramentas
de IA enviam para cima e, antes do payload chegar no provedor, troca cada segredo casado por
um token reversível do vault (o padrão) ou um marcador `[REDACTED_BY_ALCATRAZ_*]` (com
`ALCATRAZ_VAULT=0`). Com tokens ligados, as respostas do provedor também são processadas na
volta, descomprimidas e remontadas ao longo dos deltas SSE, para **restaurar** o valor
original. As respostas nunca são redigidas.

**O que é e o que não é tocado:**

| Tocado                                            | Não tocado                                                     |
| ------------------------------------------------- | -------------------------------------------------------------- |
| Corpos JSON de requisição (`Content-Type: *json*`) | Cabeçalhos de requisição e resposta, então a auth (`x-api-key`) nunca é quebrada |
| O payload de prompt/conversa enviado ao modelo    | Corpos não-JSON (tarballs do npm, downloads binários)          |
| Respostas do provedor, só para restaurar tokens do vault | Um valor dividido entre requisições separadas           |

Um corpo JSON de requisição comprimido (`gzip` ou `deflate`) é descomprimido, verificado e
enviado sem compressão. Qualquer outro encoding (`zstd`, `br`) é recusado com 415, porque o
Guard não consegue redigir um corpo que não consegue ler.

**Categorias cobertas (cerca de 100 padrões):**

- Chaves de API e tokens: OpenAI, Anthropic, Google, GitHub, Slack, Discord, AWS, Stripe, JWT
- Provedores de IA/LLM: Groq, Perplexity, Replicate, HuggingFace, OpenRouter, Cohere, Mistral
- Credenciais de nuvem: AWS (conta, ARN, sessão), Azure (assinatura, tenant, secret), GCP (service account, OAuth), Cloudflare, Firebase, DigitalOcean, Terraform, Kubernetes
- PII (Brasil): CPF, CNPJ, PIS/NIS (todos validados por checksum mod-11), CNS/SUS, CNH, título eleitoral, RENAVAM, RG, CEP, telefone, PIX, conta bancária, placas Mercosul e antigas
- Documentos nacionais (global, com contexto mais checksum): SIN canadense, IMEI, BSN holandês, NIF português, DNI espanhol, Aadhaar indiano
- PII (global): e-mail, cartão de crédito (Luhn mais prefixo do emissor), IBAN (mod-97), endereço IP, passaporte
- Chaves criptográficas: chaves privadas SSH, PGP/GPG
- Variáveis de ambiente: padrões `*_SECRET`, `*_TOKEN`, `*_PASSWORD`, credenciais SMTP e IMAP
- Git, CI e pacotes: GitHub (todos os formatos de token), GitLab, tokens npm, Docker, Atlassian
- E-mail, SMS e monitoramento: SendGrid, Mailgun, Twilio, Telegram, Sentry, New Relic

**Anti-evasão:** toda string também é checada por valores escondidos em codificação base64
ou hex (uma camada aninhada), separadores ou caracteres de largura zero entre dígitos,
dígitos full-width e não-ASCII, e sequências de dígitos invertidas. Tudo continua sujeito
aos mesmos checksums.

**Adicionando suas próprias redações (sem rebuild):** para segredos específicos do projeto
ou do usuário, adicione uma regra em `~/.alcatraz/guard-rules.yml` com `alcatraz guard add`.
Ela recarrega a quente em cerca de um segundo e não precisa mudar código. Veja
[Guard](guard.md#guard).

**Adicionando um padrão embutido (para todo mundo):**

Os padrões que vêm no projeto são regexes Go (RE2, tempo linear e sem backtracking
catastrófico) em [`platform/backend/internal/proxy/patterns.go`](../../platform/backend/internal/proxy/patterns.go).
Padrões cujo formato não é único passam por um validador de checksum, para que só documentos
válidos sejam redigidos:

```go
// Prefixo fixo (alta precisão):
{"my_service_key", re(`\bmysvc_[a-zA-Z0-9]{32}\b`), "[REDACTED_BY_ALCATRAZ_MYSVC]"},

// Guiado por contexto (para segredos sem formato único):
{"captcha_key", re(`(?i)(?:2captcha|capmonster)\s*[:=]\s*['"]?[a-zA-Z0-9]{20,}`), "[REDACTED_BY_ALCATRAZ_CAPTCHA]"},
```

Coloque as regras específicas acima dos coringas genéricos no fim do arquivo. Teste antes de reconstruir:

```bash
cd platform/backend
go test ./internal/proxy/
go build ./internal/proxy/
```

Depois reconstrua com `alcatraz run --rebuild`.

## Verificar o isolamento

```bash
alcatraz shell
# Dentro do container:
curl https://example.com          # falha: o proxy nega o domínio fora da whitelist
curl --noproxy '*' https://1.1.1.1   # também falha: sem rota de saída (rede interna)
whoami                            # alcatraz_runner
id                                # uid=1000
touch /etc/test                   # falha: o sistema de arquivos raiz é somente leitura

# Ou rode a suíte automatizada completa:
exit
alcatraz test-security
```
