*[English](../../modules/mega-brain.md) · [Português](mega-brain.md)*

> A documentação em inglês é a canônica. Se as duas divergirem, vale a inglesa.

# Mega Brain: memória persistente por projeto

> **Módulo opcional (opt-in, desligado por padrão).** Ative com
> `ALCATRAZ_MOD_MEGABRAIN=on` no `.env`, ou pela tela **Modules** da TUI, e rode
> `alcatraz run`. Enquanto estiver desligado, os hooks de sessão não carregam nem
> salvam memória, nada é escrito no vault e a memória nativa do Claude e do Gemini
> funciona normalmente.

Memória persistente por projeto, guardada no host e sincronizada entre sessões e
modelos. Ao iniciar uma sessão, o contexto é injetado automaticamente. Ao encerrar, os
aprendizados são salvos automaticamente. Não tem `load` nem `save` manual para
lembrar.

**Onde a memória vive** é definido pelo `AI_CONTEXT_PATH` no `.env`, e o padrão é
`./.ai-context`. Aponte para um vault do Obsidian ou do OneDrive para sincronizar entre
máquinas:

```bash
# .env
AI_CONTEXT_PATH=/mnt/c/Users/seu-usuario/OneDrive/Documents/AIContext
```

**Comandos disponíveis** (rode dentro do container, ou via `exec`):

```bash
mega-brain load                                # inspeciona o contexto atual
mega-brain task "nome"                         # define a tarefa ativa
mega-brain remember pattern "nome"             # salva um padrão de código/design
mega-brain remember decision "nome"            # salva uma decisão arquitetural
mega-brain remember gotcha "nome"              # salva uma pegadinha/armadilha
mega-brain remember note "nome"                # salva uma nota geral
mega-brain remember preference "nome"          # salva uma preferência (partição global; só no host, só leitura no sandbox)
mega-brain done ["aprendizado 1; aprendizado 2"]  # encerra a tarefa e salva os aprendizados
mega-brain search "termo"                      # busca no vault (projeto + global) sob demanda
mega-brain handoff "resumo; próximos passos"   # handoff de fim de sessão (injetado na próxima)
mega-brain pause "o que está em andamento"     # pausa a tarefa ativa no meio, preservando o contexto
mega-brain resume                              # recarrega uma tarefa pausada e limpa a marca PAUSED
mega-brain context                             # resumo rápido
```

**Pause em vez de `--resume`.** O `mega-brain pause` tira um retrato da tarefa em
andamento. Ele marca a tarefa como `PAUSED` e escreve o `Context/last-session.md`, que
é injetado no início da próxima sessão, então você para no meio e volta depois com
qualquer modelo, sem depender do `--resume` nativo de cada ferramenta. O
`mega-brain resume` imprime o contexto salvo e tira a tarefa da pausa.

**Rede de segurança do autosave.** O processo principal do container é um supervisor do
Mega Brain que salva automaticamente todos os projetos montados. No encerramento normal
ele captura o `SIGTERM` e roda `mega-brain pause-all` antes de sair, e também salva por
timer (`MEGABRAIN_AUTOSAVE_SECS`, padrão de 300 segundos), então até um `docker kill`
repentino ou um OOM perde no máximo essa janela. Um hook `PreCompact` do Claude Code
acrescenta um terceiro checkpoint logo antes de uma conversa longa ser compactada. Os
snapshots automáticos nunca substituem um handoff que você escreveu: o timer só marca a
tarefa ativa como `PAUSED`, e uma parada ou reinício só grava o `last-session.md` quando
não há handoff nele. Com o módulo desligado, o supervisor não grava nada.

**Contexto dinâmico por projeto.** Em um shell, o contexto do projeto atual carrega
sozinho na primeira vez que você entra no diretório `/workspace/projects/<nome>`, e de
novo sempre que você faz `cd` para outro projeto. Sem reload, sem `mega-brain load`
manual. Desative com `ALCATRAZ_NO_AUTOLOAD=1`.

No início da sessão só um **índice** das memórias é injetado, com título e uma linha
cada. A IA lê os arquivos completos sob demanda, o que mantém a janela de contexto
enxuta. Salvar de novo uma memória existente acrescenta uma seção `## Update` datada em
vez de recusar.

**Rede de segurança na compactação (Claude Code).** Logo antes do Claude comprimir uma
conversa longa, um hook `PreCompact` grava no vault um resumo das mensagens recentes,
em `Context/last-session.md`. Se a sessão morrer depois da compactação sem um handoff
decente, a próxima já começa sabendo o que estava acontecendo.

A memória é por projeto, roteada pelo nome do repositório git. O tipo `preference` é a
exceção: ele escreve numa partição global que vale para todos os projetos.

**Uma memória só, inclusive no Claude.** O system prompt do próprio Claude manda salvar
memórias no diretório nativo dele (`~/.claude/projects/<dir>/memory`), e essa instrução
tem prioridade sobre a skill do Mega Brain. Em vez de brigar com ela, o hook `SessionStart`
transforma esse diretório num **symlink para o vault** (`<projeto>/native/`): o que o Claude
grava nativamente cai no Mega Brain também. Um diretório nativo existente é copiado para o
vault primeiro e só é substituído depois que cada arquivo foi verificado lá (conflito de
nome mantém os dois; o nativo vira `<nome>.native.md`). Codex, Gemini e opencode veem essas
notas no índice de memória; o Claude já carrega o `MEMORY.md` desse diretório sozinho, então
não é listado duas vezes. Cada sessão também é avisada, uma vez, de que sua memória
persistente *é* o Mega Brain e que deve preferir `mega-brain remember <tipo>`. O Codex
guarda a memória nativa num banco de dados, não em arquivos, então recebe só a instrução
(pelo `AGENTS.md`).

**Títulos de sessão.** Quando uma sessão termina (ou o Claude a compacta), o id dela é
vinculado à tarefa ativa em `Context/sessions.tsv`. A tela Sessions da TUI usa isso para
dar à sessão o nome da tarefa.

## Fronteira de confiança

O sandbox nunca vê o vault inteiro. A pasta do vault dentro dele é um tmpfs vazio e só
leitura, e o Alcatraz monta por cima apenas:

- a **pasta de cada projeto montado**, com leitura e escrita (`<vault>/<projeto>`, ou
  `<vault>/<MEGABRAIN_GROUP_DIR>/<projeto>` para repositórios agrupados);
- o **`_global`**, só leitura.

Assim, um agente trabalhando num projeto não consegue ler nem alterar a memória de outro
projeto, nem plantar instruções nas preferências de `_global`, que todo projeto carrega. Por
isso, dentro do sandbox, o `mega-brain remember preference` recusa e explica o motivo:
adicione preferências globais no host, em `<AI_CONTEXT_PATH>/_global/preferences/` (markdown
puro). Um projeto adicionado depois do start ganha a pasta dele no próximo restart, assim
como os arquivos; até lá, os comandos de memória dele falham com uma mensagem clara em vez
de gravar num lugar que se perde.

Projetos montados **juntos** no mesmo container ainda dividem a mesma zona de confiança:
cada um alcança os arquivos dos outros e, portanto, as pastas deles. Rode repositórios em
que você não confia numa sessão separada, não ao lado dos que confia. Uma pasta de projeto
chamada `_global`, ou com o mesmo nome de `MEGABRAIN_GROUP_DIR`, é recusada no start, porque
a pasta dela seria a global ou a do grupo. Revise `_global/` de vez em quando.

## Configurações relacionadas no `.env`

| Variável | Padrão | Descrição |
| -------- | ------ | --------- |
| `AI_CONTEXT_PATH` | `./.ai-context` | Caminho no host para o vault de memória. Aponte para uma pasta do Obsidian ou OneDrive para sincronizar entre máquinas. |
| `MEGABRAIN_AUTOSAVE_SECS` | `300` | Intervalo do autosave periódico, em segundos. `0` desliga o timer, embora o snapshot no SIGTERM continue valendo. |
| `MEGABRAIN_GROUP_PREFIX` | (nenhum) | Repositórios cujo nome começa com este prefixo são agrupados numa subpasta do vault. Use junto com `MEGABRAIN_GROUP_DIR`. |
| `MEGABRAIN_GROUP_DIR` | (nenhum) | Nome da subpasta do vault usada quando o repositório casa com o prefixo. Por exemplo, prefixo `acme-` e dir `Acme` dá `{vault}/Acme/acme-web`. |
