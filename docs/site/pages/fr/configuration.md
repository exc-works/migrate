# Configuration

Depuis le dossier du projet, générez puis modifiez `migration_config.yml` :

```sh
migrate new config
```

## Connexion à la base

Cette configuration PostgreSQL lit la connexion dans `DATABASE_DSN` :

```yaml
# Type de base
dialect: postgres
# Définir DATABASE_DSN avant l’exécution
data_source_name: "${DATABASE_DSN}"
# Dossier des fichiers de migration
migration_source: migrations
# Table des versions appliquées
schema_name: migration_schema
```

| Champ | Rôle | Valeur par défaut |
| --- | --- | --- |
| `dialect` | Type de base | `postgres` |
| `data_source_name` | Connexion unique, incompatible avec `data_sources` | Obligatoire en mode unique |
| `data_sources` | Connexions nommées | Désactivé |
| `migration_source` | Dossier des migrations | `migrations` |
| `schema_name` | Table d’historique | `migration_schema` |
| `working_directory` | Base de recherche des fichiers | Dossier courant |
| `migrate_out_of_order` | Appliquer les versions en attente plus anciennes | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### Exemples de connexion

Adaptez hôte, port, base ou service Oracle et définissez `DB_USER` et `DB_PASSWORD`. SQLite utilise directement un chemin de fichier.

::: code-group

```yaml [PostgreSQL]
dialect: postgres
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@db.example:5432/app?sslmode=require"
```

```yaml [MySQL]
dialect: mysql
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [MariaDB]
dialect: mariadb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [SQLite]
dialect: sqlite
data_source_name: "./demo.sqlite"
```

```yaml [Oracle]
dialect: oracle
data_source_name: "oracle://${DB_USER}:${DB_PASSWORD}@db.example:1521/FREEPDB1"
```

```yaml [SQL Server]
dialect: mssql
data_source_name: "sqlserver://${DB_USER}:${DB_PASSWORD}@db.example:1433?database=app"
```

```yaml [ClickHouse]
dialect: clickhouse
data_source_name: "clickhouse://${DB_USER}:${DB_PASSWORD}@db.example:9000/app"
```

```yaml [TiDB]
dialect: tidb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:4000)/app?parseTime=true"
```

```yaml [Redshift]
dialect: redshift
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@cluster.example:5439/app?sslmode=require"
```

:::

Dans une URL, encodez les caractères spéciaux du nom et du mot de passe (`@`, `:`, `/`). Les variables ne sont pas encodées automatiquement. Le format `user:password@tcp(...)` de MySQL/MariaDB/TiDB n’utilise pas cet encodage. Réglez TLS/SSL selon les exigences du serveur.

### Niveaux de journalisation {#logging}

| Valeur | Messages affichés |
| --- | --- |
| `debug` | Débogage, informations, avertissements, erreurs |
| `info` | Informations, avertissements, erreurs |
| `warn` | Avertissements et erreurs ; alias `warning` |
| `error` | Erreurs uniquement |

```yaml
logger_level: debug # Afficher les messages de débogage
```

## Variables d’environnement {#environment-variables}

`${DATABASE_DSN}` exige une variable définie. `${DB_NAME:app}` utilise `app` si la variable manque. Réutilisez le YAML entre environnements, en fournissant les identifiants par variables ou coffre de secrets. Hôte SSH, utilisateur et adresse du proxy acceptent aussi ces modèles.

## Ordre de recherche {#configuration-file-search-order}

Dans le dossier de travail, le premier fichier existant est utilisé :

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

Les fichiers ne sont pas fusionnés. Un fichier sélectionné invalide ou illisible provoque une erreur. Avec `-c`, seul le fichier indiqué est consulté, même s’il manque.

```sh
migrate -c ./configs/dev.yml status
```

## Générer selon le besoin

| Besoin | Commande |
| --- | --- |
| Une base | `migrate new config` |
| Nom personnalisé | `migrate new config dev.yml` |
| Plusieurs bases | `migrate new config --multi` |
| Quatre bases | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| Clé privée | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| Mot de passe SSH | `migrate new config --ssh-tunnel --ssh-auth password` |
| Proxy SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| Proxy HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

Combinez les options. L’écrasement exige `--force`. Toutes les options sont dans `migrate new config --help`.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## Plusieurs bases {#multiple-databases}

Remplacez `data_source_name` par `data_sources`. Type de base, fichiers et nom de table d’historique sont partagés. Les noms générés commencent à `shard_0`, avec les variables `SHARD_0_DSN`, etc.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Connexion à la première base
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Connexion à la seconde base
```

![Fichiers → shard_0 / shard_1 → Résultats](../assets/diagrams/multiple-databases-fr.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

Chaque base choisit les versions en attente selon son propre historique et les applique dans l’ordre. Les versions réussies sont ignorées aux exécutions suivantes. `new version` crée un seul fichier partagé. Au plus 8 bases sont traitées simultanément par défaut ; `--parallel 1` impose un traitement séquentiel.

```sh
migrate up --parallel 4
migrate status --output json
```

Une erreur n’arrête pas les autres bases. Les résultats sont regroupés par nom et toute erreur produit un code de sortie non nul. Ce n’est pas une transaction entre bases : les changements ailleurs restent appliqués. Ctrl+C arrête les nouveaux traitements et annule ceux en cours.

Un `ssh_tunnel` global sert de configuration commune. Un objet SSH local le remplace entièrement ; absent ou `null`, il l’hérite. Voir [SSH](./ssh-tunnels). Ne configurez chaque base réelle qu’une fois, ne lancez pas de migrations concurrentes dessus et ne modifiez pas les dépendances pendant l’exécution. Vérifiez données et historique avant de relancer après un échec.

## Configurer les hooks de cycle de vie {#lifecycle-hooks}

Un hook de cycle de vie exécute une tâche à un moment choisi de `migrate up` ou `migrate down`. Il permet de préparer l'exécution, de vérifier les données avant la validation ou de communiquer le résultat.

`migrate new config` fournit des exemples YAML commentés pour les 12 phases. Pour générer un exemple JSON modifiable, lancez `migrate new config --format json --hook-examples`. Gardez les phases utiles et préparez leurs fichiers avant de migrer.

### Quand chaque hook s'exécute

| Clé de configuration | Moment de l'exécution |
| --- | --- |
| `before_up` | Une fois le plan prêt et avant la première migration, par exemple pour une sauvegarde. |
| `before_each_up` | Avant chaque migration, après la préparation de sa transaction ou de sa connexion. |
| `after_each_up` | Après la migration et avant l'écriture de l'historique et la validation de l'étape. |
| `after_each_up_error` | Après le nettoyage si la migration, `after_each_up`, l'écriture de l'historique ou la validation échoue ou est annulée. |
| `after_up` | Lorsque toutes les migrations sont validées, par exemple pour un audit ou une notification. |
| `after_up_error` | Si une étape échoue ou est annulée après un `before_up` réussi, y compris un échec de `before_each_up`. |
| `before_down` | Une fois le plan prêt et avant la première annulation de migration, par exemple pour une sauvegarde. |
| `before_each_down` | Avant chaque annulation de migration, après la préparation de sa transaction ou de sa connexion. |
| `after_each_down` | Après l'annulation de la migration, avant la suppression de son historique et la validation. |
| `after_each_down_error` | Après le nettoyage si l'annulation, `after_each_down`, la suppression de l'historique ou la validation échoue ou est interrompue. |
| `after_down` | Lorsque toutes les annulations sont validées, par exemple pour un audit ou une notification. |
| `after_down_error` | Si une étape d'annulation échoue ou est interrompue après un `before_down` réussi, y compris un échec de `before_each_down`. |

Les hooks d'une même phase s'exécutent dans l'ordre de la configuration.

Un plan vide ne lance aucun hook. Un échec de `before_up` ou `before_down` arrête l'exécution avant la première étape.

Chaque exemple utilise un projet SQLite avec des migrations en attente dans `migrations/`. Utilisez une seule configuration à la fois. Pour combiner les exemples, réunissez les phases dans une section `hooks`.

### Journaliser une exécution réussie en SQL

Enregistrez le SQL dans `hooks/audit-up.sql`, relativement au fichier de configuration. `after_up` écrit l'entrée d'audit à la fin d'un `up` réussi. Terminez chaque instruction SQL par un point-virgule.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_up:
    - name: record apply audit
      sql: hooks/audit-up.sql
      timeout: 5s
```

```sql
CREATE TABLE IF NOT EXISTS migration_audit (
  run_kind TEXT NOT NULL,
  recorded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO migration_audit (run_kind) VALUES ('up');
```

### Vérifier le remplissage des données avec un script

`V2__backfill_email.sql` doit renseigner `users.email` pour tous les utilisateurs. Enregistrez le script dans `hooks/verify-email-backfill.js`. La fonction synchrone exportée `run(db, event)` lit la version et lève une erreur si des adresses manquent. Une étape transactionnelle est alors annulée. `script` accepte JS, TS et MJS. `event` est en lecture seule.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_each_up:
    - name: verify email backfill
      script: hooks/verify-email-backfill.js
      timeout: 5s
```

```js
export function run(db, event) {
  if (event.version !== "2") return;

  const missing = db.query("SELECT id FROM users WHERE email IS NULL LIMIT 1");
  if (missing.length > 0) {
    throw new Error("email backfill left NULL values");
  }
}
```

### Signaler un échec avec une commande

Enregistrez le script dans `hooks/notify.sh`. Le tableau `command` démarre `sh` dans le répertoire `hooks`. Le processus hérite de l'environnement et reçoit `MIGRATE_VERSION` et `MIGRATE_ERROR`. Remplacez `printf` par la commande de notification de votre équipe.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
error_hook_timeout: 30s
hooks:
  after_up_error:
    - name: report failure
      command: ["sh", "notify.sh"]
      working_dir: hooks
      timeout: 10s
```

```sh
#!/bin/sh
printf 'Migration %s failed: %s\n' "${MIGRATE_VERSION:-unknown}" "$MIGRATE_ERROR" >&2
```

### Prévisualiser et exécuter les exemples

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` affiche les hooks du scénario de réussite sans les exécuter. Avec `data_sources`, chaque base exécute ses hooks indépendamment.

Les chemins relatifs des fichiers SQL et des scripts, ainsi que `working_dir`, sont résolus à partir du répertoire du fichier de configuration. Choisissez un seul mode d'exécution par hook. `timeout`, par exemple `5s`, limite un hook. `error_hook_timeout` limite chaque phase d'erreur et vaut `30s` par défaut.

Les hooks SQL et les scripts avant ou après une étape transactionnelle partagent sa transaction. Les hooks d'erreur s'exécutent après le nettoyage. Une commande externe qui se connecte à la base ouvre une session distincte. Si `after_up` ou `after_down` échoue en fin d'exécution, les étapes ont déjà été validées.

En Go, enregistrez vos fonctions de rappel dans `migrate.Config.Hooks` et accédez à la base avec `migrate.HookEvent.DB`.

## Dossier de travail

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` détermine la recherche de configuration et remplace `working_directory`. `migration_source` relatif est résolu depuis ce dossier ; `-c` seul ne le déplace pas. Les chemins SSH relatifs partent du dossier du fichier de configuration.

## Sources de migration distantes {#remote-migration-directories}

Utilisez `migration_source` pour sélectionner un dossier GitHub à un commit précis ou un préfixe S3 dédié à une version. Par défaut, GitHub fournit une archive ZIP via son API. Avec `github.transport: ssh`, la CLI utilise la configuration OpenSSH du compte qui l’exécute. S3 utilise la chaîne d’identifiants du SDK AWS. Les bases partagent le téléchargement, puis chacune exécute son plan et ses hooks.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
