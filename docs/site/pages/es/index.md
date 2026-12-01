---
layout: home
hero:
  name: migrate
  text: "Gestiona los cambios de tus bases de datos."
  tagline: "Migraciones ordenadas, para una base de datos o muchas."
  actions:
    - theme: brand
      text: "Empezar"
      link: ./quick-start
    - theme: alt
      text: "Ver documentación"
      link: ./guide
features:
  - title: "Elige el origen de las migraciones"
    details: "Lee una carpeta local, una versión en GitHub o un prefijo de S3 una vez por despliegue. Cada base aplica sus versiones pendientes."
    link: "./configuration#remote-migration-directories"
    linkText: "Configurar el origen"
  - title: "Hooks del ciclo de vida"
    details: "Valida los datos antes del commit, registra una ejecución correcta o notifica un fallo."
    link: "./configuration#lifecycle-hooks"
    linkText: "Configurar hooks"
  - title: "Muchas bases, una herramienta"
    details: "Compatible con PostgreSQL, MySQL, MariaDB, SQLite, Oracle, SQL Server, ClickHouse, TiDB y Redshift."
    link: "./databases"
    linkText: "Ver compatibilidad"
  - title: "Migraciones SQL y scripts"
    details: "Escribe migraciones en SQL, TS, JS o MJS."
    link: "./scripting"
    linkText: "Escribir scripts"
  - title: "Actualizar varias bases"
    details: "Comparte archivos, ejecútalos en paralelo y conserva un historial independiente para cada base."
    link: "./configuration#multiple-databases"
    linkText: "Configurar varias bases"
  - title: "Variables de entorno"
    details: "Mantén la configuración en YAML y cambia las conexiones según el entorno."
    link: "./configuration#environment-variables"
    linkText: "Configurar conexiones"
  - title: "Túneles SSH y proxies"
    details: "Accede mediante un bastión con contraseña, clave privada o SSH Agent, y un proxy SOCKS5 o HTTP CONNECT opcional."
    link: "./ssh-tunnels"
    linkText: "Conexiones remotas"
  - title: "Previsualizar, validar y revertir"
    details: "Revisa el plan, detecta cambios en archivos aplicados y revierte versiones con Down."
    link: "./applying"
    linkText: "Aplicar cambios"
---
