# Atualizando

Rode o instalador de novo. Ele baixa a última release, confere contra o `checksums.txt` e
troca o binário:

```bash
curl -fsSL https://raw.githubusercontent.com/rythelle/alcatraz/main/install.sh | bash
```

A CLI e as imagens dela sempre têm a mesma versão. O próximo `alcatraz run` baixa as imagens
da nova versão; se não for possível, avisa em uma linha e as constrói localmente. Suas
configurações (`.env`, o workspace salvo e os aliases) são levadas para a nova pasta de
runtime, `~/.alcatraz/runtime/<versão>/`.

## A partir de um checkout do código

Quem instalou com `./install.sh --from-source` (contribuidores) atualiza assim:

```bash
cp -r .ai-context ~/alcatraz-vault-backup   # seguro barato (veja abaixo)
git pull
./install.sh --from-source                  # reconstrói a CLI
alcatraz run --rebuild                      # ou -b
```

**Aqui o `--rebuild` não é opcional.** Partes do Alcatraz ficam dentro das imagens, em
especial o `alcatraz-helper` (o binário estático que os shims e os hooks do Mega Brain
chamam) e, agora que a lista de domínios foi para a imagem do Lighthouse, o
`squid.d/00-base.conf`. Os scripts em si são bind-mounted e atualizam no instante em que
você dá `git pull`. Se pular o rebuild, os scripts atualizados vão procurar um binário que
ainda não existe. Eles falham de forma explícita (`alcatraz-helper not found — rebuild the
image`), mas o Mega Brain não grava nada até você reconstruir.

## O que sobrevive e o que não

Nada no caminho de atualização toca nos seus dados. Vale entender *por quê*, para distinguir
um comando seguro de um destrutivo:

| O quê | Onde vive | Sobrevive a |
|---|---|---|
| Vault do Mega Brain | diretório no host: `.ai-context/`, ou `AI_CONTEXT_PATH` | `git pull`, rebuild, `down` |
| `.env` | host, ignorado pelo git | `git pull`, rebuild, `down` |
| Logins dos agentes (Claude, Gemini, Codex, opencode) | volumes nomeados do Docker | rebuild, `down` |
| Histórico do shell (`~/.bash_history` na jail) | volume nomeado do Docker (home da sandbox) | rebuild, `down` |
| Seus projetos | bind-mount do host | tudo |

O vault e o `.env` estão no `.gitignore`, então o `git pull` não tem como sobrescrevê-los. O
backup do trecho acima serve para o outro cenário: clonar o Alcatraz do zero em outro lugar
em vez de dar pull. Aí você copia o `.ai-context/` na mão, ou aponta o `AI_CONTEXT_PATH`
para o local antigo.

> **Nunca rode `docker compose down -v`.** O `-v` apaga os volumes nomeados e leva junto
> todos os logins dos agentes. O `down` sozinho é seguro, e o `alcatraz stop` também.

## Se algo parecer errado depois

```bash
alcatraz status              # containers, módulos, pilha de egress
alcatraz modules             # quais módulos resolveram on/off, e de onde
alcatraz logs proxy          # linhas TCP_DENIED nomeiam o domínio que falta
ls .ai-context/              # o vault deve estar exatamente onde estava
```
