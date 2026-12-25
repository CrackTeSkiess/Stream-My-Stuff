# Serveur

Il faut Go 1.27 ou plus récent pour compiler, et `ffmpeg` sur la machine qui fait tourner le serveur.

## Essayer

```bash
go build ./cmd/stream-my-stuff
./stream-my-stuff adduser -admin MON_NOM
./stream-my-stuff serve -library /chemin/vers/la/musique
```

Le serveur n'écoute que sur `127.0.0.1:8080`. L'option `-addr :8080` l'ouvre au réseau local, mais les mots de
passe y circulent alors en clair : à réserver aux essais. `serve -h` liste les autres options.

## Compiler pour le Pi 3

Depuis n'importe quel ordinateur, pour Raspberry Pi OS 64 bits :

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' ./cmd/stream-my-stuff
```

## API

Les adresses commencent par `/api/v1`. Après `POST /auth/login`, envoyer `Authorization: Bearer <token>` ;
un navigateur peut se contenter du cookie reçu. Les listes acceptent `limit` (500 au plus) et `offset`.

| Adresse | Rôle |
|---|---|
| `POST /auth/login` | `{"name", "password", "device"}` donne un jeton |
| `POST /auth/logout` | Ferme la session |
| `GET /me`, `PUT /me/password` | Compte ; mot de passe avec `{"current", "new"}` |
| `GET /me/sessions`, `DELETE /me/sessions/{id}` | Appareils connectés |
| `GET /artists` | Artistes |
| `GET /albums?artist=`, `GET /albums/{id}` | Albums, et un album avec ses morceaux |
| `GET /tracks?artist=`, `GET /tracks/{id}` | Morceaux |
| `GET /search?q=` | Artistes, albums et morceaux |
| `GET /tracks/{id}/stream?quality=&start=` | Écoute |
| `POST /tracks/{id}/prepare?quality=` | Convertit à l'avance |
| `GET`, `POST /admin/users` | Comptes ; création avec `{"name", "password", "isAdmin"}` |
| `PUT /admin/users/{id}/password`, `DELETE /admin/users/{id}` | Gestion d'un compte |
| `GET`, `POST /admin/scan` | État de l'analyse, ou lancement |

### Écoute

`quality` vaut `original` (par défaut), `256`, `192`, `128`, `96` ou `64`. C'est un maximum : un fichier déjà
assez léger est envoyé tel quel.

La réponse précise ce qui est vraiment envoyé avec `X-Stream-Format`, `X-Stream-Bitrate` et `X-Stream-Start`.
Pour avancer dans le morceau, regarder `Accept-Ranges` :

- `bytes` : le fichier est complet, utiliser `Range` normalement ; `start` est ignoré.
- `none` : la conversion est en cours, refaire la demande avec `start=<secondes>`.

## Tests

```bash
go test ./...
```

Les tests fabriquent leurs fichiers audio avec ffmpeg.
