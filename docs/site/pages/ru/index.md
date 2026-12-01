---
layout: home
hero:
  name: migrate
  text: "Управляйте изменениями баз данных."
  tagline: "Упорядоченные миграции для одной базы или нескольких."
  actions:
    - theme: brand
      text: "Начать"
      link: ./quick-start
    - theme: alt
      text: "Документация"
      link: ./guide
features:
  - title: "Источники миграций"
    details: "Прочитайте файлы из локального каталога, релиза GitHub или префикса S3 один раз и примените недостающие версии к каждой базе."
    link: "./configuration#remote-migration-directories"
    linkText: "Настроить источник"
  - title: "Хуки жизненного цикла"
    details: "Проверяйте данные до фиксации транзакции, записывайте результат запуска или отправляйте уведомления о сбоях."
    link: "./configuration#lifecycle-hooks"
    linkText: "Настроить хуки"
  - title: "Много баз, один инструмент"
    details: "PostgreSQL, MySQL, MariaDB, SQLite, Oracle, SQL Server, ClickHouse, TiDB и Redshift."
    link: "./databases"
    linkText: "Проверить поддержку"
  - title: "SQL и скрипты"
    details: "Пишите миграции в файлах SQL, TS, JS или MJS."
    link: "./scripting"
    linkText: "Написать скрипт"
  - title: "Обновление нескольких баз"
    details: "Общие файлы, параллельное выполнение и отдельная история и результаты каждой базы."
    link: "./configuration#multiple-databases"
    linkText: "Настроить несколько баз"
  - title: "Переменные окружения"
    details: "Настройки проекта в YAML, выбор подключений для каждого окружения через переменные."
    link: "./configuration#environment-variables"
    linkText: "Настроить подключения"
  - title: "SSH-туннели и прокси"
    details: "Подключение через бастион по паролю, ключу или SSH Agent, с необязательным SOCKS5 или HTTP CONNECT."
    link: "./ssh-tunnels"
    linkText: "Удалённое подключение"
  - title: "Просмотр, проверка и откат"
    details: "Проверяйте план, находите изменения применённых файлов и отменяйте версии через Down."
    link: "./applying"
    linkText: "Применить изменения"
---
