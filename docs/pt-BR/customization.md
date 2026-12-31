# Personalização

## Recursos e ferramentas extras

**Aumentar recursos** editando o `docker-compose.go.yml`:

```yaml
cpus: 2.0       # float, sem aspas
mem_limit: 8g
memswap_limit: 8g
```

**Adicionar variáveis de ambiente:**

```yaml
# docker-compose.go.yml
environment:
    - NODE_ENV=production
    - MY_VAR=value
```

**Montar um volume extra (somente leitura):**

```yaml
# docker-compose.go.yml
volumes:
    - /caminho/externo:/workspace/data:ro
```

**Instalar ferramentas adicionais** adicionando passos `RUN` ao `Dockerfile.alcatraz` e rodando `alcatraz run --rebuild`.

## Trocando o ambiente de desenvolvimento (runtime da linguagem)

A sandbox traz de propósito **um** runtime de linguagem: o Node. Nada além disso, então sem
Python, sem JDK, sem toolchain de Rust. Todo interpretador extra parado na imagem é mais uma
ferramenta pronta para uma dependência comprometida ou um agente com prompt injection usar,
então a imagem carrega só o que o seu projeto realmente precisa.

O que significa que, se você trabalha em outra stack, você muda a imagem. São três edições e
um rebuild.

**1. A camada de runtime no `Dockerfile.alcatraz`.** Ela está marcada por um comentário de
faixa, `LANGUAGE RUNTIME LAYER` até `END LANGUAGE RUNTIME LAYER`. Adicione sua stack ali
dentro. Java 21 e Maven, por exemplo:

```dockerfile
# --- Add another stack here ---
USER root
RUN apt-get update && apt-get install -y --no-install-recommends \
        openjdk-21-jdk-headless maven \
    && rm -rf /var/lib/apt/lists/*
USER alcatraz_runner
ENV JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64
```

Repare no par `USER root` e `USER alcatraz_runner`. Tudo depois da troca no Dockerfile roda
como usuário sem privilégios, e tem que continuar assim, porque o container em si nunca roda
como root.

**O Alcatraz não se importa com o que você coloca aqui.** Esta camada é o seu ambiente de
desenvolvimento, nada além disso. Os shims (`spawn`, `websearch`) e os hooks do Mega Brain
falam com o `alcatraz-helper`, um binário estático e sem dependências, compilado em um
estágio separado do build e instalado *acima* desta camada, então trocar o Node por um JDK
não quebra nada do produto.

O que você realmente perde ao remover o Node são agentes, porque **a Gemini CLI e o Codex
são pacotes npm**. Claude Code e opencode são binários autônomos e sobrevivem. Para um
projeto Java, o normal é *adicionar* o JDK e manter o Node por causa desses dois.

**2. Os domínios do registro no `squid.d/00-base.conf`.** O Lighthouse bloqueia tudo que não está na
allowlist, então um build que baixa dependências falha até o registro dele ser listado.
Existe um bloco marcado exatamente para isso:

```squid
acl allowed_domains dstdomain .repo.maven.apache.org
acl allowed_domains dstdomain .repo1.maven.org
```

Os mais comuns: Java `repo.maven.apache.org`, `repo1.maven.org`, `plugins.gradle.org`,
`services.gradle.org` · Python `pypi.org`, `files.pythonhosted.org` · Rust
`crates.io`, `static.crates.io` · Go `proxy.golang.org`, `sum.golang.org` · .NET
`api.nuget.org` · PHP `repo.packagist.org`. Adicione só os que você realmente usa. A
allowlist é um controle de segurança, não uma lista de conveniência.

**3. O banner de ferramentas** (opcional). O bloco `init.sh` no fim do
`Dockerfile.alcatraz` imprime o que está disponível no boot, então adicione uma linha da sua
stack para que você e o agente vejam que ela está lá.

Depois reconstrua:

```bash
alcatraz run --rebuild
alcatraz shell
java -version    # dentro da sandbox
```

Se um build travar ou falhar num download, quase sempre é a allowlist. Confira com
`alcatraz logs proxy` e procure uma linha `TCP_DENIED` citando o host que você esqueceu de
adicionar.

**Ficando sem Node.** Para tirar o Node por completo, numa imagem só de Java ou Go por
exemplo, apague o bloco `RUN` do NVM/Node e os dois passos `npm install -g` da Gemini CLI e
do Codex, e remova `.npmjs.com` e `.npmjs.org` do `squid.d/00-base.conf`. A encanação do próprio
Alcatraz continua funcionando, pelo motivo acima: tudo que é interno passa pelo
`alcatraz-helper`, que fica acima da camada de runtime e não tem dependência nenhuma. O
único custo real é perder a Gemini CLI e o Codex junto com o Node, enquanto Claude Code e
opencode continuam funcionando.
