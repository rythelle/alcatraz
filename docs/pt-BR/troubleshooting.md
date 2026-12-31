# Solução de problemas

**`'cpus' expected type 'float32', got unconvertible type 'string'`** quer dizer que você está no Docker Compose V1. Instale o V2: `sudo apt-get install -y docker-compose-plugin`.

**`Could not pull ghcr.io/...: building locally instead`** significa que as imagens da versão da sua CLI não estavam disponíveis (sem rede, ou a release não tem imagens). Não há nada de errado: o Alcatraz as constrói a partir do repositório, o que leva alguns minutos na primeira vez. `alcatraz build` força uma construção local quando você quiser.

**`this feature is not supported on Windows`**: o `spawn` e o `websearch` precisam de um tratamento de diretórios à prova de symlink que o Windows não tem, então esses dois módulos ficam indisponíveis lá. O resto funciona.

**"Cannot connect to Docker daemon"**: rode `sudo usermod -aG docker $USER && newgrp docker`.

**O container não sobe**: veja o `alcatraz logs` e depois tente `alcatraz clean && alcatraz run`.

**O comando estoura o timeout**: aumente com `TIMEOUT_SECONDS=900 alcatraz exec 'comando-longo'`.

**Limite de memória excedido**: aumente o `mem_limit` no `docker-compose.go.yml`.

**O opencode demora para abrir.** A TUI dele (opentui) interroga o terminal na inicialização sobre posição do cursor, paleta de cores, suporte ao teclado do Kitty e bracketed paste, e espera as respostas. Terminais que respondem rápido mostram a interface em um ou dois segundos; os que ignoram algumas consultas fazem o opencode cair em timeouts, e o primeiro frame chega alguns segundos depois. O Alcatraz também define `OPENCODE_DISABLE_AUTOUPDATE=1`, já que a checagem de versão passaria pelo Guard e pelo Lighthouse a cada execução e a sandbox não consegue se atualizar mesmo, com root somente leitura e o binário embutido na imagem. A TUI completa é o padrão e o Enter funciona normalmente. Se preferir a interface de linha, sem alt-screen e sem interrogar o terminal, rode `ALCATRAZ_OPENCODE_MINI=1 opencode` ou `opencode --mini`. Subcomandos como `opencode run` e `opencode auth` nunca são modificados. Uma dica: exporte uma chave de provedor (`ANTHROPIC_API_KEY`, por exemplo) no host antes do `alcatraz run`, e o opencode a pega do ambiente e pula o prompt de chave de API por completo.
