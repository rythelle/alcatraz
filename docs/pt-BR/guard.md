# Guard

Toda requisição JSON que as ferramentas de IA mandam para cima passa por um proxy MITM que
redige segredos e PII **antes** de chegarem no provedor. A cobertura embutida vem ligada
por padrão e não precisa de configuração. Além dela, um único arquivo no host permite
adicionar suas próprias redações, esconder código proprietário e ajustar a sensibilidade.

**Cobertura embutida (cerca de 100 categorias, sempre ligada):** chaves de API e tokens,
credenciais de nuvem, chaves privadas SSH e PGP, URLs de banco, e-mails, cartões de crédito
e números de documentos nacionais. Os padrões de documento e cartão de alto valor são
**validados por checksum**: Luhn para cartões, SIN canadense e IMEI; mod-11 para CPF, CNPJ
e PIS brasileiros e NIF português; mod-97 para IBAN; o teste dos 11 holandês para o BSN; a
letra de controle do DNI espanhol; e Verhoeff para o Aadhaar indiano. Só números
estruturalmente válidos são redigidos, então sósias aleatórios passam ilesos.

**Anti-evasão (sempre ligada).** A detecção também pega dados reescritos para escapar dos
padrões literais: codificação base64 e hex (incluindo uma camada aninhada), dígitos
separados por caracteres separadores ou de largura zero, dígitos full-width e não-ASCII, e
sequências de dígitos invertidas. Os mesmos checksums continuam valendo, então dados falsos
continuam passando. A única coisa que um proxy sem estado não pega é um valor dividido
entre requisições *separadas*.

**Tokenização reversível (ligada por padrão).** Em vez de destruir um valor com um marcador
`[REDACTED]`, o Guard troca por um token opaco e mantém o mapeamento em memória **dentro do
container**. O provedor só vê o token. Quando o modelo o devolve no texto, o Guard restaura
o valor real no caminho da resposta (o gzip é descomprimido e o texto é remontado ao longo
dos deltas SSE) antes da CLI de IA ler. Assim a redação para de quebrar fluxos que precisam
do valor, e nada sensível sai da caixa. Use `ALCATRAZ_VAULT=0` para voltar aos marcadores
destrutivos. A lista `allow` continua igual e ainda é a saída para valores que podem
legitimamente sair em texto claro.

## Configuração: `~/.alcatraz/guard-rules.yml`

Suas regras próprias vivem em `~/.alcatraz/guard-rules.yml`. O arquivo é montado **somente
leitura no backend** e recarregado a quente cerca de um segundo depois de salvo. Ele
**nunca** é montado dentro da sandbox, então sua lista de segredos nunca viaja junto com o
código. Se o YAML não fizer parse, o backend mantém a última versão válida e registra o
problema, então a proteção nunca cai. Se ele já estiver quebrado quando o Guard sobe, não
existe versão válida para manter: o Guard recusa requisições JSON com 415 até você corrigir
o arquivo.

O arquivo é criado sozinho no primeiro uso. Edite direto, ou gerencie pela CLI:

```bash
alcatraz guard add --name formula --literal "k = 1.4423" --replace "[FORMULA]"
alcatraz guard add --name acme --regex 'AcmeAlgo(V[0-9]+)?'
alcatraz guard list                 # mostra as regras próprias (valores mascarados)
alcatraz guard mode strict          # balanced (padrão) | strict
alcatraz guard test "meu CPF é 529.982.247-25"   # passa o texto pelo motor ao vivo
alcatraz guard status               # contagem de regras, modo, estado de recarga do backend
alcatraz guard audit                # resumo do que foi redigido (valores nunca são mostrados)
```

Ou use a tela Guard na TUI: aperte `g` no menu principal.

**O arquivo tem quatro seções.**

**1. `redact`, as suas próprias regras**, para esconder código proprietário, constantes e nomes internos.

Cada regra precisa de um `name` e exatamente um entre `literal` (casamento exato) ou `regex` (sintaxe RE2 do Go):

```yaml
redact:
  - name: proprietary-formula
    literal: "correction_factor = 1.4423"
    replace: "[PROPRIETARY_FORMULA]"
  
  - name: acme-algorithm
    regex: 'AcmeAlgo(V[0-9]+)?'
    replace: "[INTERNAL_ALGORITHM]"
  
  - name: customer-ids
    regex: 'customer_id["\']?\s*[:=]\s*["\']?([A-Z]{3}[0-9]{6})'
    replace: "[CUSTOMER_ID]"
```

Sem o `replace`, o padrão é `[REDACTED_BY_ALCATRAZ_CUSTOM]`.

**2. `allow`, valores que nunca devem ser redigidos.**

Útil para dados falsos estruturalmente válidos em fixtures de teste, que de outro modo disparariam os padrões embutidos:

```yaml
allow:
  - "111.444.777-35"              # CPF falso (dispararia o padrão embutido)
  - "4111 1111 1111 1111"         # cartão falso (dispararia o validador de Luhn)
  - "test.user@example.com"       # e-mail de fixture que nunca deve ser redigido
```

Aqui só valem casamentos exatos. Sem regex.

**3. `markers`, para esconder código inline**, mantendo ele na sandbox e fora do provedor.

Envolva um bloco de código entre os marcadores de início e fim. Ele é substituído antes do payload subir, mas continua rodando normalmente dentro do container:

```yaml
markers:
  enabled: true
  start: "alcatraz:hide-start"
  end: "alcatraz:hide-end"
  replace: "[CODE_HIDDEN_BY_ALCATRAZ]"
```

No código, em qualquer estilo de comentário:

```js
// alcatraz:hide-start
const SECRET_API_KEY = "sk-super-secret-key-12345";
const INTERNAL_FORMULA = 42 * 1.4423;
// alcatraz:hide-end
const result = INTERNAL_FORMULA * inputValue;
```

O bloco aparece como `[CODE_HIDDEN_BY_ALCATRAZ]` no prompt enviado ao provedor de IA, mas roda normalmente na sandbox. **Um marcador de início não fechado falha fechado**, ou seja, tudo do marcador até o fim do valor é redigido. O mesmo vale para um marcador de fim sem início antes dele, que é o que aparece numa leitura parcial que começa dentro do bloco: tudo do começo do valor até esse marcador é redigido. Uma busca que imprime linhas soltas de dentro de um bloco (`grep`, por exemplo) não mostra marcador nenhum, então os marcadores não cobrem esse caso; use uma regra `redact` para valores que nunca podem sair.

**4. `mode`, o nível de sensibilidade.**

- `balanced` (o padrão) redige segredos bem estruturados, como chaves de API e cartões e documentos com checksum válido, mais as transformações anti-evasão
- `strict` redige também sósias sem contexto, como SSNs soltos, placas Mercosul e CEPs com hífen, ao custo de mais falsos positivos

```yaml
mode: balanced
```

Mude pela CLI com `alcatraz guard mode strict`, ou pela tecla `m` na tela Guard da TUI.

## Um `~/.alcatraz/guard-rules.yml` completo

```yaml
redact:
  - name: datadog-key
    regex: 'dd_trace_id["\']?\s*[:=]\s*["\']?[a-f0-9]{32}'
    replace: "[DATADOG_KEY]"
  
  - name: internal-endpoint
    literal: "https://internal.acme.local/api"
    replace: "[INTERNAL_ENDPOINT]"

allow:
  - "529.982.247-25"  # CPF falso para testes

markers:
  enabled: true
  start: "alcatraz:hide-start"
  end: "alcatraz:hide-end"
  replace: "[CODE_HIDDEN]"

mode: balanced
```

## Dados de mock: valores de teste que passam

IAs adoram inventar fixtures realistas: um CPF com dígito verificador válido, um cartão que
passa no Luhn. O Guard redige esses valores e o teste que a IA acabou de escrever quebra sem
motivo aparente. Por isso o Guard sempre deixa passar três conjuntos de **literais exatos**
(nunca regex, que abriria um bypass previsível):

- um **pacote embutido** de dados de teste documentados publicamente: cartões de teste das
  bandeiras (`4111111111111111`, `5555555555554444`, …), alguns CPFs/CNPJs válidos
  amplamente publicados, emails RFC 2606 (`user@example.com`), telefones fictícios
  reservados e chaves com formato de teste ([`pack.yml`](../../platform/backend/internal/mocks/pack.yml));
- o **`.alcatraz/mocks.yml`** de cada projeto montado, commitado no repo para o time todo:
  ```yaml
  mocks:
    cpf:   ["529.982.247-25"]
    email: ["qa.team@example.org"]
  ```
- a lista global `allow:` do `guard-rules.yml`.

Toda sessão de IA recebe no início a lista efetiva do seu projeto, com a regra de usar só
esses valores em mocks, fixtures e testes. Precisa de outro?

```bash
alcatraz guard allow "529.982.247-25" --type cpf   # mocks.yml do projeto atual
alcatraz guard allow "x@corp.com" --global         # guard-rules.yml
alcatraz guard mocks                               # lista efetiva, por origem
alcatraz guard mocks --approve                     # revisa e aprova valores PENDENTES dos projetos
```

Adicione só valores **fictícios**: depois de liberado, o valor deixa de ser protegido em
todos os projetos (o proxy não sabe de qual projeto vem a requisição, então libera a união).
Edições no `mocks.yml` entram em poucos segundos; um arquivo quebrado é ignorado, o que
significa mais redação, nunca menos.

O `mocks.yml` de um projeto fica num repositório em que o sandbox pode escrever, então um
repo clonado ou um agente consegue editá-lo. Por isso o Guard só aceita um valor desse
arquivo quando ele mesmo redigiria **aquele valor exato, sozinho e inteiro**: um cartão,
CPF, CNPJ, e-mail, telefone ou chave completos. Pedaços (`-`, `@`, `sk-ant-`), palavras de
contexto (`password=`, `Bearer`) e valores curtos são ignorados e registrados no log. Os
valores de mock também só passam como **palavra inteira**, nunca como parte de um número,
endereço ou chave maior. Qualquer outro valor vai na lista global, que só o host edita.

Essa checagem de formato não distingue uma chave fictícia de uma real, então os valores
de projeto também precisam de **aprovação no host**: o Guard só aceita um valor se o
SHA-256 dele estiver em `~/.alcatraz/mock-approvals`, um arquivo do host montado só leitura
no Guard e nunca no sandbox. O `guard allow` aprova o valor que grava. O que chegar ao
`mocks.yml` por outro caminho (um agente copiando uma chave do `.env`, o commit de um
colega depois de um `git pull`) aparece como **PENDING** no `guard mocks` e continua
redigido até você aprovar, um valor por vez, com `guard mocks --approve`. As sessões ainda
podem listar um valor pendente para a IA; o Guard só continua redigindo.

## O que o Guard faz e o que não faz

**✅ O que ele cobre:**
- Corpos de requisição JSON, ou seja, os prompts e payloads enviados aos provedores de IA
- Todos os hosts que passam pelo proxy (Claude, Gemini, OpenAI, GitHub e os demais)
- Marcadores inline de código, regras próprias e as transformações anti-evasão (base64, hex, quebrado, invertido)
- Respostas do provedor, mas apenas para **restaurar** tokens do vault. Elas nunca são redigidas

**❌ O que ele não cobre:**
- Cabeçalhos de requisição e resposta, então cabeçalhos de auth como `x-api-key` nunca são quebrados
- Uploads não-JSON, como tarballs do npm e blobs binários
- Arquivos ou código que você roda inteiramente dentro da sandbox
- Um valor dividido entre requisições *separadas*, já que um proxy sem estado não tem o que correlacionar

O Guard é um filtro de conteúdo de melhor esforço, não um controle rígido de egresso. Veja [Camadas de segurança](security.md#camadas-de-segurança) para o quadro completo de defesa em profundidade.

> **Dica:** rode `alcatraz guard test "seu texto aqui"` para conferir se algo vai ser redigido antes de chegar no provedor.

## Relatório de uso de tokens (`alcatraz stats`)

O Guard fica no fio entre cada CLI de IA e seu provedor, então também mede o uso de tokens.
Não precisa de cooperação das CLIs, e funciona igual para Claude Code, Gemini, Codex e
opencode:

```bash
alcatraz stats
```

```
DATE        MODEL                  REQS       INPUT      OUTPUT  CACHE READ  CACHE WRITE
2026-07-04  claude-sonnet-4-5        42       81.3k       12.4k        1.2M        18.9k
2026-07-04  gemini-2.5-flash          5        10.2k        3.1k          0            0
TOTAL                                47       91.5k       15.5k        1.2M        18.9k
```

Os campos `usage` de cada resposta (nos formatos Anthropic, OpenAI ou Gemini) são gravados
em `stats.jsonl` no volume de auditoria e agregados por dia e modelo. **Só a contagem de
tokens é reportada.** Ela é extraída literalmente da própria resposta do provedor, então é
exata. Um valor em dinheiro é deliberadamente omitido: só o provedor consegue precificar
uma requisição com exatidão, dados o preço ao vivo, os descontos por volume e lote, e os
multiplicadores de cache de cada provedor. Os corpos de resposta são escaneados em trânsito
e nunca armazenados.
