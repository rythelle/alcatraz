# Construindo sobre o Alcatraz

Você pode construir sua própria ferramenta em cima das imagens do Alcatraz, em vez de fazer um fork deste repositório. Esta página lista a interface que permanece estável. **Tudo que não está listado aqui é interno** e pode mudar em qualquer release.

As imagens são publicadas no GHCR para linux/amd64 e linux/arm64, com as tags `vX.Y.Z` e `latest`:

| Imagem | O que é |
|---|---|
| `ghcr.io/<owner>/alcatraz-guard` | Guard, o proxy sanitizador |
| `ghcr.io/<owner>/alcatraz-lighthouse` | Lighthouse, o proxy de saída (Squid) com a lista de domínios do Alcatraz |
| `ghcr.io/<owner>/alcatraz` | a sandbox com as CLIs de IA |

Fixe uma tag exata em tudo que você distribuir. As tags seguem semver: quebrar qualquer item abaixo exige uma major version.

## Guard

- Escuta na porta 8080 como proxy HTTP(S). Aponte os clientes para ele com `HTTP_PROXY` / `HTTPS_PROXY`.
- As regras vêm de `$ALCATRAZ_CONFIG_DIR/guard-rules.yml`. No compose padrão esse diretório é `~/.alcatraz`, montado somente leitura em `/etc/alcatraz`. O arquivo é recarregado a quente. Nunca monte esse diretório na sandbox.
- Ele gera uma CA e exporta **só o certificado** para `/shared-certs` (`ca-cert.pem`). Monte esse volume somente leitura nos clientes e confie nele (`SSL_CERT_FILE`, `NODE_EXTRA_CA_CERTS`). A chave privada fica em outro volume (`ca-private`) que só o Guard monta, e nunca vai para `/shared-certs`.
- Dois modos além do proxy:
  - `-check` lê um payload no stdin e escreve o resultado sanitizado no stdout, usando o mesmo motor e o mesmo arquivo de regras do proxy ao vivo. Use para testar suas regras.
  - `-stats` imprime o relatório agregado de uso de tokens e sai.

## Lighthouse

- Aceita clientes somente do Guard. Qualquer outro endereço de origem é recusado, então não coloque nada entre o seu cliente e o Guard que o contorne.
- A lista base de domínios fica dentro da imagem. Para permitir mais domínios, monte seus próprios fragmentos em `/etc/squid/alcatraz.d/*.conf`. Cada um é configuração simples do Squid, por exemplo:

  ```
  acl allowed_domains dstdomain .example.com
  ```

  Monte um diretório nesse caminho; ele substitui o marcador vazio da imagem, o que é inofensivo. A lista base fica em outro lugar da imagem e nunca é escondida pelo seu mount.

## O que não faz parte da interface

Os nomes de serviço e o layout do compose, os nomes dos volumes, os arquivos dentro das imagens, os pacotes Go (`internal/` é interno), os arquivos de estado da própria CLI e a TUI. Se você precisa de algum deles, abra uma issue e ele pode ser promovido para esta página.
