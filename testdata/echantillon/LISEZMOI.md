# Échantillon de test

Ce dossier contient 34 documents et 8 archives pour vérifier DRFinder en quelques secondes (1,5 Mo). Le résultat attendu de chaque fichier, avec son niveau, est dans `attendus.csv`.

| Dossier | Contenu | Attendu |
|---|---|---|
| `fr/`, `en/` | Marquages écrits en texte (corps, en-tête, pied de page, filigrane, page 5) et marquages en image (tampons, scans, tampon incliné) | 15 fichiers marqués |
| `niveaux/` | Confidentialité industrielle C1 à C3, Secret avec C3, ancienne mention Très Secret Défense, pièges « annexe C2 » et « C0 – Public » | 6 marqués, 2 sans marquage |
| `archives/` | Documents dans des archives ZIP, ZIP imbriqué, 7z, RAR, tar.gz ; ZIP et 7z protégés par mot de passe ; archive sans document | 9 résultats : 5 marqués, 2 sans marquage, 2 erreurs |
| `negatifs/` | Textes banals, logo en image, scan sans marquage | aucun marquage |
| `pieges/` | PDF corrompu, fichier vide, verrou Word `~$`, `.txt`, deux marquages, sous-dossier profond | 2 erreurs, 2 ignorés, 2 marqués |

Sur l'ensemble, le résultat attendu est de **41 résultats, dont 28 marqués, 9 sans marquage et 4 en erreur**. Chaque document d'une archive compte comme un résultat.

Les fichiers dont le nom contient « tampon », « scan » ou « image » ne sont détectés que si la lecture des images est activée.

- `tools/testgen/gen_niveaux.py` régénère les fichiers de `niveaux/`.
- `tools/testgen/gen_archives.py` régénère les archives de `archives/` (commande `7z` nécessaire).
- `tools/testgen/gen_tests.py` génère le jeu complet (environ 350 fichiers).
