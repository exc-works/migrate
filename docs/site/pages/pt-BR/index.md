---
layout: home
hero:
  name: migrate
  text: "Gerencie mudanças no banco de dados."
  tagline: "Migrações em ordem, para um banco ou muitos."
  actions:
    - theme: brand
      text: "Começar"
      link: ./quick-start
    - theme: alt
      text: "Ler a documentação"
      link: ./guide
features:
  - title: "Escolha a origem das migrações"
    details: "Leia um diretório local, uma versão no GitHub ou um prefixo do S3 uma vez por implantação. Cada banco aplica suas versões pendentes."
    link: "./configuration#remote-migration-directories"
    linkText: "Configurar a origem"
  - title: "Hooks do ciclo de vida"
    details: "Valide dados antes do commit, registre uma execução bem-sucedida ou envie um alerta em caso de falha."
    link: "./configuration#lifecycle-hooks"
    linkText: "Configurar hooks"
  - title: "Vários bancos, uma ferramenta"
    details: "PostgreSQL, MySQL, MariaDB, SQLite, Oracle, SQL Server, ClickHouse, TiDB e Redshift."
    link: "./databases"
    linkText: "Ver compatibilidade"
  - title: "Migrações SQL e scripts"
    details: "Escreva migrações em arquivos SQL, TS, JS ou MJS."
    link: "./scripting"
    linkText: "Escrever scripts"
  - title: "Atualizar vários bancos"
    details: "Compartilhe os arquivos, execute em paralelo e mantenha histórico e resultados por banco."
    link: "./configuration#multiple-databases"
    linkText: "Configurar vários bancos"
  - title: "Variáveis de ambiente"
    details: "Mantenha as configurações em YAML e escolha as conexões de cada ambiente."
    link: "./configuration#environment-variables"
    linkText: "Configurar conexões"
  - title: "Túneis SSH e proxies"
    details: "Conecte por um bastion com senha, chave privada ou SSH Agent e proxy SOCKS5 ou HTTP CONNECT opcional."
    link: "./ssh-tunnels"
    linkText: "Conexões remotas"
  - title: "Prévia, validação e reversão"
    details: "Confira o plano, detecte alterações em arquivos aplicados e reverta versões com Down."
    link: "./applying"
    linkText: "Aplicar mudanças"
---
