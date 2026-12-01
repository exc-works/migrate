---
layout: home
hero:
  name: migrate
  text: "Datenbankänderungen verwalten."
  tagline: "Geordnete Migrationen – für eine Datenbank oder viele."
  actions:
    - theme: brand
      text: "Loslegen"
      link: ./quick-start
    - theme: alt
      text: "Dokumentation lesen"
      link: ./guide
features:
  - title: "Migrationsquellen wählen"
    details: "Ein lokales Verzeichnis, einen GitHub-Stand oder ein S3-Präfix einmal einlesen und pro Datenbank die ausstehenden Versionen anwenden."
    link: "./configuration#remote-migration-directories"
    linkText: "Quelle konfigurieren"
  - title: "Lebenszyklus-Hooks"
    details: "Daten vor dem Commit prüfen, erfolgreiche Läufe protokollieren oder bei Fehlern eine Meldung auslösen."
    link: "./configuration#lifecycle-hooks"
    linkText: "Hooks konfigurieren"
  - title: "Viele Datenbanken, ein Werkzeug"
    details: "PostgreSQL, MySQL, MariaDB, SQLite, Oracle, SQL Server, ClickHouse, TiDB und Redshift."
    link: "./databases"
    linkText: "Unterstützung prüfen"
  - title: "SQL und Skripte"
    details: "Migrationen lassen sich als SQL-, TS-, JS- oder MJS-Dateien schreiben."
    link: "./scripting"
    linkText: "Skripte schreiben"
  - title: "Mehrere Datenbanken aktualisieren"
    details: "Gemeinsame Dateien parallel ausführen und Verlauf sowie Ergebnisse je Datenbank führen."
    link: "./configuration#multiple-databases"
    linkText: "Mehrere Verbindungen"
  - title: "Umgebungsvariablen"
    details: "Projekteinstellungen in YAML verwalten und Verbindungen je Umgebung auswählen."
    link: "./configuration#environment-variables"
    linkText: "Verbindungen einrichten"
  - title: "SSH-Tunnel und Proxys"
    details: "Bastion-Verbindungen mit Passwort, privatem Schlüssel oder SSH Agent sowie optional SOCKS5 oder HTTP CONNECT."
    link: "./ssh-tunnels"
    linkText: "Entfernte Verbindungen"
  - title: "Vorschau, Prüfung und Rücknahme"
    details: "Änderungen vorab prüfen, bearbeitete Verlaufsdateien erkennen und Versionen mit Down zurücknehmen."
    link: "./applying"
    linkText: "Änderungen ausführen"
---
