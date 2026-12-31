<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./logo.png">
    <source media="(prefers-color-scheme: light)" srcset="./logo-light.png">
    <img src="./logo-light.png" alt="Alcatraz" width="420">
  </picture>
</p>

<p align="center">
  <a href="README.md">English</a> · <b>Português</b>
</p>

> **A documentação em inglês é a canônica.** Esta tradução acompanha o
> [README.md](README.md). Se as duas divergirem, vale a inglesa.

# Alcatraz: sandbox isolada para ferramentas de IA

O Alcatraz roda agentes de código com IA (Claude Code, Gemini CLI, OpenAI Codex e opencode) dentro de um container Docker, para que eles trabalhem no seu código sem ter a sua máquina inteira à disposição.

Tudo que o container manda para fora passa por dois proxies. Primeiro o **Guard**, um proxy MITM em Go que tira os segredos do payload antes de qualquer provedor de IA ver. E faz isso de forma reversível: o modelo só recebe um token opaco, e o valor real volta ao lugar no caminho de volta. Depois vem o **Lighthouse**, um proxy Squid que só deixa passar domínios de uma lista explícita.

---

## Por quê

Agentes de código com IA leem o seu código inteiro, escrevem arquivos e chamam APIs externas. Esse poder traz riscos fáceis de ignorar:

- **Segredos vazam nos prompts.** Um agente que lê o seu projeto lê `.env`, tokens e chaves privadas, e manda tudo ao provedor como está. O Guard redige cerca de 100 categorias de segredos antes de saírem da sua máquina, mesmo codificados ou picados.
- **Acesso irrestrito ao sistema de arquivos.** O agente pode mexer em tudo que o seu usuário alcança. No Alcatraz o filesystem raiz é somente leitura e só o `/workspace` (o seu projeto) é gravável.
- **Ataques à cadeia de suprimentos.** Um pacote comprometido pode exfiltrar o seu ambiente por um script `postinstall`. Dentro do Alcatraz ele não lê o seu diretório home nem faz syscalls de nível de host.
- **Rede aberta.** A sandbox não tem rota para fora. Toda requisição passa pelo Lighthouse, que só libera os domínios de que as ferramentas precisam. Isso vale até contra um processo que ignora o proxy.

O agente continua fazendo o trabalho dele (ler seu código, instalar dependências, chamar o provedor de IA), enquanto o alcance dele fica dentro do `/workspace` e o tráfego é filtrado e limpo de segredos. Os detalhes estão em [Segurança](docs/pt-BR/security.md).

---

## O core e os módulos ao redor dele

O Alcatraz é uma ideia, rodar um agente de IA com segurança, mais recursos opcionais que você liga quando quiser.

```
 host                       Docker
┌──────────────┐   ┌───────────────────────────────────────────┐
│ alcatraz CLI │──▶│ sandbox ──▶ Guard ──▶ Lighthouse ──▶ web  │
│ projeto, .env│   │ (agente)   (redige)   (lista de domínios) │
└──────────────┘   └───────────────────────────────────────────┘
```

- **Core, sempre ligado:** a **sandbox** (container somente leitura, `/workspace` gravável), o **Lighthouse** (rede só interna mais lista de domínios) e o **Guard** (redação reversível de segredos).
- **Rede de segurança, ligada por padrão:** **checkpoints** (desfazer de arquivos), **sessions** (retomar uma conversa) e **stats** (relatório de tokens e custo).
- **Módulos opcionais, desligados por padrão:** [Mega Brain](docs/pt-BR/modules/mega-brain.md) (memória por projeto), [spawn](docs/pt-BR/modules/spawn.md) (sandboxes irmãs descartáveis) e [websearch](docs/pt-BR/modules/websearch.md) (buscas na web feitas pelo host).

Ligue e desligue módulos pela tela **Modules** da TUI, com `alcatraz modules spawn on` ou no bloco `ALCATRAZ_MOD_*` do `.env`. Veja [Configuração](docs/pt-BR/configuration.md).

---

## Instalação

Você precisa do Docker 20.10+ com o plugin Compose V2 (não o antigo `docker-compose` standalone, que falha no Docker Engine 25+).

- **Linux:** `sudo apt-get install -y docker.io docker-compose-plugin`, depois `sudo usermod -aG docker $USER && newgrp docker`.
- **macOS:** `brew install docker docker-compose`, ou o Docker Desktop.
- **Windows:** use WSL2 com Docker Desktop e rode tudo pelo shell do WSL.

Depois:

```bash
curl -fsSL https://raw.githubusercontent.com/rythelle/alcatraz/main/install.sh | bash
```

O instalador baixa o binário do seu sistema e arquitetura (Linux e macOS; os builds de Windows ficam na [página de releases](https://github.com/rythelle/alcatraz/releases)), confere contra o `checksums.txt` e instala em `~/.local/bin`. Se o checksum não bater, ele para e não instala nada. Rode de novo para atualizar. Quem contribui pode compilar a partir do código com `./install.sh --from-source`.

O primeiro `alcatraz run` baixa as imagens da sua versão, ou as constrói se não for possível baixar, o que leva alguns minutos. Depois disso, subir o container leva segundos.

---

## Início rápido

```bash
alcatraz run ~/projects/my-app      # monta um projeto e sobe a sandbox
alcatraz shell                      # abre um shell dentro dela
alcatraz exec 'claude "refatore o módulo de auth"'
alcatraz stop                       # pare quando terminar
```

Rode `alcatraz` sem argumentos para a TUI interativa, a forma mais fácil de começar. Também dá para salvar um projeto uma vez (`alcatraz save myapp ~/projects/my-app`) e usar o nome curto daí em diante (`alcatraz run myapp`). Faça login em cada ferramenta de IA uma vez dentro do shell: os logins persistem entre `stop` e `run`. Veja [Configuração](docs/pt-BR/configuration.md#credenciais).

---

## Documentação

| Página | O que tem |
|---|---|
| [Comandos](docs/pt-BR/commands.md) | todos os comandos, a TUI, checkpoints, sessions |
| [Configuração](docs/pt-BR/configuration.md) | `.env`, módulos, credenciais, identidade git |
| [Guard](docs/pt-BR/guard.md) | regras, dados de mock, o que faz e o que não faz, o relatório de stats |
| [Segurança](docs/pt-BR/security.md) | camadas, domínios permitidos, como a sanitização funciona, verificar o isolamento |
| [Personalização](docs/pt-BR/customization.md) | trocar o runtime da linguagem e outras mudanças |
| [Atualizando](docs/pt-BR/upgrading.md) | atualizar, e o que sobrevive |
| [Solução de problemas](docs/pt-BR/troubleshooting.md) | problemas comuns |
| [Construindo sobre o Alcatraz](docs/pt-BR/building-on-alcatraz.md) | a interface estável para ferramentas feitas sobre as imagens |
| Módulos | [Mega Brain](docs/pt-BR/modules/mega-brain.md), [spawn](docs/pt-BR/modules/spawn.md), [websearch](docs/pt-BR/modules/websearch.md) |

---

## Contribuindo

Contribuições são bem-vindas. O projeto é deliberadamente focado, uma sandbox para ferramentas de IA e não um framework de containers de uso geral, então as melhores contribuições ficam dentro desse escopo: novos padrões do Guard, suporte a mais ferramentas de IA, endurecimento de segurança e correções de bugs.

1. Faça um fork do repositório e crie uma branch a partir da `main`.
2. Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat(escopo): ...`, em minúsculas).
3. Rode `go test ./...` em `platform/backend`, `platform/cli` e `platform/sandbox-helper`, e as suítes em `tests/`. Novos padrões do Guard precisam de casos de teste em `platform/backend/internal/proxy/`.
4. A documentação fica em `docs/` e `docs/pt-BR/`: mude as duas juntas (uma checagem no CI exige isso).

Para adicionar um novo modelo de IA ao Mega Brain, veja `mega-brain/ADDING-NEW-MODEL.md`.
