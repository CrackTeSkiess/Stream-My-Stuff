# Stream My Stuff : document de conception

Statut : étape 1 (serveur) développée, reste à mesurer sur le Pi. Étape 2 (web)
développée. Les points encore ouverts sont en section 9.

## 1. Besoin

- Serveur de musique personnel sur un Raspberry Pi 3 sans écran.
- Application Android.
- Interface web d'administration, avec ajout manuel de musique.
- Plusieurs utilisateurs, à la maison et à l'extérieur.
- Plusieurs milliers de morceaux, en FLAC et en MP3 de débits variés.
- Débit (bitrate) sélectionnable dans l'application.
- Tout est développé ici, sans s'appuyer sur un serveur existant.

## 2. Contraintes du Pi 3

| Contrainte | Conséquence |
|---|---|
| 1 Go de RAM | Un seul service léger, pas de Docker ni de base de données séparée |
| Processeur modeste | Conversions limitées, mises en cache et préparées à l'avance |
| USB et Ethernet partagent le même bus USB 2.0 | Sans effet notable sur l'audio, mais les gros envois de fichiers seront lents |
| Carte SD fragile | Musique, base et cache sur un disque USB ; la SD ne porte que le système |

Ordre de grandeur pour 5 000 morceaux de 4 minutes : environ 150 Go si tout est en FLAC (30 Mo par
morceau), environ 50 Go si tout est en MP3 320 kb/s.

## 3. Choix techniques

| Partie | Choix | Raison |
|---|---|---|
| Serveur | Go | Un seul exécutable, peu de RAM, bien adapté au streaming simultané |
| Base | SQLite (mode WAL, recherche FTS5) | Aucun service supplémentaire |
| Audio | ffmpeg et ffprobe | Lecture des tags, contrôle des fichiers, conversion |
| Web | Svelte, compilé et intégré à l'exécutable | Le Pi ne sert que des fichiers statiques |
| Android | Kotlin, Jetpack Compose, Media3 | Lecture en arrière-plan, écran verrouillé, Bluetooth, téléchargements |
| Accès extérieur | Tailscale | Aucun port ouvert sur la box |
| Déploiement | Service systemd sur Raspberry Pi OS Lite 64 bits | Démarrage automatique, redémarrage en cas de panne |

Deux choix ont changé depuis le premier échange :

- **Flutter devient Kotlin.** L'application ne vise qu'Android, et Media3 couvre directement les parties
  les plus délicates d'un lecteur audio.
- **Python et Docker deviennent Go et systemd.** L'objectif est de garder la RAM du Pi 3 pour ffmpeg et le
  cache disque.

## 4. Choix du débit

### Dans l'application

Qualités proposées : **Original, 256, 192, 128, 96 et 64 kb/s**. Tout ce qui n'est pas « Original » est
converti en Opus, plus efficace que le MP3 à débit égal.

- Trois réglages séparés : Wi-Fi, données mobiles, téléchargements.
- Un sélecteur dans le lecteur permet de changer pour l'écoute en cours. La lecture reprend à la même position.
- Le lecteur affiche ce qui est réellement reçu, par exemple « FLAC, original » ou « Opus 128 ».

Valeurs par défaut : Original en Wi-Fi, 128 en données mobiles, 192 pour les téléchargements.

### Règle appliquée par le serveur

Le débit demandé est un **maximum** : on n'augmente jamais le débit d'un fichier, cela l'alourdirait sans
améliorer le son.

| Source | Demande | Résultat |
|---|---|---|
| FLAC | Original | FLAC tel quel |
| FLAC | 192 | Opus 192 |
| MP3 320 | 128 | Opus 128 |
| MP3 128 | 192 | MP3 128 tel quel |
| MP3 VBR, 190 en moyenne | 192 | MP3 tel quel |

### Conversion et cache

1. L'application demande `GET /api/v1/tracks/{id}/stream?quality=128`.
2. Si l'original convient ou si la version est déjà en cache, le serveur envoie le fichier. L'avance rapide
   fonctionne alors avec les requêtes HTTP `Range`.
3. Sinon, ffmpeg convertit et le serveur envoie le résultat au fil de l'eau, tout en l'écrivant en cache.
4. Si l'utilisateur avance au-delà de la partie déjà convertie, l'application redemande le flux avec
   `start=<secondes>`. Ce flux partiel n'est pas mis en cache. L'en-tête `Accept-Ranges` indique le cas :
   `bytes` pour un fichier complet, `none` pour une conversion en cours.
5. Pendant l'écoute, l'application fait préparer le morceau suivant.

Garde-fous :

- Deux conversions simultanées au maximum au départ, à ajuster après mesure. L'écoute en cours passe avant
  les préparations.
- Deux demandes identiques partagent la même conversion.
- Le cache a une taille maximale (20 Go par défaut) et supprime les fichiers utilisés le moins récemment.
- La clé de cache contient le chemin, la taille, la date du fichier et le débit : un fichier modifié est
  reconverti. L'empreinte audio n'est pas utilisée ici, car elle oblige à relire chaque fichier.
- Une conversion que personne n'écoute est interrompue si un auditeur attend une place.

À titre indicatif, 5 000 morceaux en 128 kb/s occupent environ 20 Go.

## 5. Ajout de musique

Deux entrées : glisser-déposer dans l'interface web, ou analyse d'un dossier copié sur le disque pour
l'import initial.

1. Le fichier arrive dans `.stream-my-stuff/incoming/`, dans le dossier de musique mais ignoré par l'analyse.
   Rester sur le même disque permet de le ranger sans le recopier.
2. ffprobe vérifie que c'est bien de l'audio et lit les tags, la durée, le débit et la pochette.
3. Le serveur cherche les doublons : exact par empreinte audio, probable par artiste, titre et durée. En cas
   de doublon probable, l'administrateur choisit la version à garder. L'empreinte des morceaux déjà présents
   n'est calculée que s'ils ont le même format et la même durée que le fichier reçu.
4. L'administrateur corrige les tags si besoin.
5. Le fichier est rangé dans `Artiste de l'album/Album/01 - Titre.ext`, ou `1-01 - Titre.ext` avec un numéro de
   disque.

Les tags corrigés sont écrits dans une copie, qui remplace l'original seulement après vérification : même son,
et tags demandés bien présents. Les autres tags sont conservés. Corriger un morceau ne déplace pas son fichier.

Une suppression, ou un remplacement par une meilleure version, passe par une corbeille. Elle ne se vide que sur
demande. Le serveur refuse les envois s'il reste moins de 500 Mo sur le disque.

La pochette d'un album est celle de ses fichiers, sinon une image `cover`, `folder`, `front` ou `album` placée
dans leur dossier.

## 6. Utilisateurs et sécurité

- Rôles : **administrateur** (musique, comptes) et **auditeur** (écoute).
- Bibliothèque commune ; playlists, favoris et historique propres à chacun.
- Une playlist peut être partagée en lecture avec les autres utilisateurs.
- Mots de passe hachés avec Argon2id, réglé pour la mémoire du Pi.
- Une session par appareil, révocable depuis le web.
- Pas d'inscription libre : l'administrateur crée les comptes.

### Accès extérieur

Tailscale donne la même adresse à la maison et dehors. L'offre gratuite accepte jusqu'à 6 utilisateurs, pour
un usage non commercial. Deux limites à connaître : chaque utilisateur doit installer Tailscale, et Android
n'accepte qu'un seul VPN actif à la fois.

Si cela gêne, l'alternative est un nom de domaine avec Caddy et un port ouvert sur la box. Il faudra alors
ajouter une limitation des tentatives de connexion et des mises à jour de sécurité automatiques.

## 7. API et données

Une seule API sert le web et Android. Voici la cible ; ce qui existe déjà est décrit dans `server/README.md`.

```
POST   /api/v1/auth/login
GET    /api/v1/artists | albums | tracks
GET    /api/v1/search?q=
GET    /api/v1/tracks/{id}/stream?quality=&start=
POST   /api/v1/tracks/{id}/prepare?quality=
GET    /api/v1/albums/{id}/cover?size=
CRUD   /api/v1/playlists
PUT    /api/v1/favorites/{trackId}
POST   /api/v1/plays
POST   /api/v1/admin/uploads
PATCH  /api/v1/admin/tracks/{id}
CRUD   /api/v1/admin/users
GET    /api/v1/admin/status
```

Tables principales : `users`, `sessions`, `artists`, `albums`, `tracks`, `playlists`, `playlist_tracks`,
`favorites`, `plays`, `uploads`. Le cache n'a pas de table : la date des fichiers suffit pour savoir lesquels
supprimer. Un morceau disparu du disque est masqué, pas supprimé, pour survivre à un disque débranché.

La compatibilité OpenSubsonic devient optionnelle. Elle permettrait d'utiliser des applications tierces,
mais ajoute une deuxième API à maintenir. Si on la fait, elle utilisera des clés d'API révocables : son
authentification historique, `md5(mot de passe + sel)`, est incompatible avec des mots de passe hachés.

### Organisation du dépôt

```
server/    API Go, conversion, analyse des fichiers
web/       interface d'administration
android/   application
deploy/    service systemd, installation, sauvegarde
docs/
```

## 8. Étapes

| Étape | Contenu | Terminé quand |
|---|---|---|
| 0. Mesure | Vitesse de conversion sur le Pi | Le nombre de conversions simultanées est fixé |
| 1. Serveur | Comptes, analyse d'un dossier, recherche, streaming, débit, cache | Un navigateur lit un FLAC en Opus 128 avec avance rapide |
| 2. Web | Envoi, tags, pochettes, doublons, utilisateurs, état du disque, lecteur simple | Un album s'ajoute sans passer par SSH |
| 3. Déploiement | systemd, Tailscale, sauvegarde quotidienne de la base | Le serveur revient seul après une coupure de courant |
| 4. Android | Navigation, lecteur, file d'attente, playlists, choix du débit | Une heure d'écoute en 4G, écran verrouillé, sans interruption |
| 5. Hors ligne | Téléchargement au débit choisi | Une playlist se lit en mode avion |

Plus tard : MusicBrainz, paroles, normalisation du volume, statistiques, Android Auto, sortie audio du Pi.

### Mesure de l'étape 0

Je n'ai pas trouvé de mesure publiée fiable pour l'encodage Opus sur Pi 3. À lancer sur le Pi avec un vrai
FLAC :

```bash
sudo apt install ffmpeg
ffmpeg -benchmark -i morceau.flac -map 0:a:0 -c:a libopus -b:a 128k -f null -
```

La valeur `speed=` indique la vitesse : `10x` signifie qu'un morceau de 4 minutes est converti en 24 secondes.
Lancer aussi deux conversions en parallèle. Si c'est trop lent, réduire `-compression_level` (10 par défaut).

## 9. Points à décider

1. **Accès extérieur :** combien d'utilisateurs, et acceptent-ils d'installer Tailscale ?
2. **Stockage :** quel disque, et où va la sauvegarde de la musique ?
3. **Débit montant de la connexion :** il limite l'écoute en FLAC à l'extérieur (environ 1 Mb/s par auditeur).
