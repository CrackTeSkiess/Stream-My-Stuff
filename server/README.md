# Serveur

La machine qui fait tourner le serveur a seulement besoin de `ffmpeg`.

## Récupérer le programme pour le Pi 3

Chaque passage de la [vérification automatique](https://github.com/CrackTeSkiess/Stream-My-Stuff/actions) produit
`stream-my-stuff-arm64`, à télécharger en bas de sa page (connexion à GitHub nécessaire). Il convient à Raspberry
Pi OS 64 bits et contient l'interface web. Après l'avoir copié sur le Pi : `chmod +x stream-my-stuff`.

## Compiler

Il faut Go 1.27 et Node 22.12, ou plus récents. L'interface web se compile en premier, car elle est intégrée au
programme. Sans cette étape, le serveur fonctionne mais n'a pas d'interface.

```bash
(cd ../web && npm ci && npm run build)
go build ./cmd/stream-my-stuff
```

Pour le Pi 3, remplacer la dernière commande par :

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' ./cmd/stream-my-stuff
```

## Essayer

```bash
./stream-my-stuff adduser -admin MON_NOM
./stream-my-stuff serve -library /chemin/vers/la/musique
```

Ouvrir ensuite <http://127.0.0.1:8080>. Le serveur n'écoute que sur cette adresse. L'option `-addr :8080` l'ouvre au réseau local, mais les mots de
passe y circulent alors en clair : à réserver aux essais. `serve -h` liste les autres options.

Pour ajouter de la musique ou corriger des tags, le serveur doit pouvoir écrire dans le dossier de musique. Il y
crée un dossier `.stream-my-stuff` pour les envois en attente et la corbeille.

## API

Les adresses commencent par `/api/v1`. Après `POST /auth/login`, envoyer `Authorization: Bearer <token>` ;
un navigateur peut se contenter du cookie reçu. Les listes acceptent `limit` (500 au plus) et `offset`.

| Adresse | Rôle |
|---|---|
| `POST /auth/login` | `{"name", "password", "device"}` donne un jeton |
| `POST /auth/logout` | Ferme la session |
| `GET /me`, `PUT /me/password` | Compte ; mot de passe avec `{"current", "new"}` |
| `GET /me/sessions`, `DELETE /me/sessions/{id}` | Appareils connectés |
| `GET /artists`, `GET /artists/{id}` | Artistes |
| `GET /albums?artist=`, `GET /albums/{id}` | Albums, et un album avec ses morceaux |
| `GET /albums/{id}/cover?size=&v=` | Pochette JPEG, `size` vaut `300` ou `1000`. Avec `v` égal au champ `cover`, elle peut rester en cache |
| `GET /tracks?artist=`, `GET /tracks/{id}` | Morceaux |
| `GET /search?q=` | Artistes, albums et morceaux |
| `GET /tracks/{id}/stream?quality=&start=` | Écoute |
| `POST /tracks/{id}/prepare?quality=` | Convertit à l'avance |
| `GET`, `POST /admin/users` | Comptes ; création avec `{"name", "password", "isAdmin"}` |
| `PUT /admin/users/{id}/password`, `DELETE /admin/users/{id}` | Gestion d'un compte |
| `GET`, `POST /admin/scan` | État de l'analyse, ou lancement |
| `GET /admin/status` | Disque, bibliothèque, cache, analyse |
| `PATCH /admin/tracks/{id}` | Corrige des tags, voir plus bas |
| `PUT /admin/tracks/{id}/cover` | Remplace la pochette ; le corps est l'image |
| `DELETE /admin/tracks/{id}` | Met un morceau à la corbeille |
| `GET /admin/uploads`, `POST /admin/uploads?name=` | Fichiers en attente, ou envoi ; le corps est le fichier |
| `POST /admin/uploads/{id}/import` | Ajoute le fichier, avec `{"tags", "replace"}` facultatifs |
| `DELETE /admin/uploads/{id}` | Abandonne le fichier |
| `GET`, `DELETE /admin/trash` | Contenu de la corbeille, ou suppression définitive |
| `POST /admin/trash/{id}/restore` | Remet un morceau à sa place |

### Tags

`title`, `artist`, `album`, `albumArtist`, `genre`, `trackNo`, `discNo` et `year`. Un champ absent ne change pas ;
un texte vide ou un zéro efface le tag. Seuls le genre, les numéros et l'année peuvent être effacés.

`replace` est l'identifiant d'un morceau que le fichier envoyé remplace.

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
