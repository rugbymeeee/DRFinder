# Échantillon de test

26 documents pour vérifier DRFinder en quelques secondes (1,5 Mo). Le résultat attendu de chaque fichier est dans `attendus.csv`.

| Dossier | Contenu | Attendu |
|---|---|---|
| `fr/`, `en/` | Marquages en texte (corps, en-tête, pied de page, filigrane, page 5) et en image (tampons, scans, tampon incliné) | 15 fichiers marqués |
| `negatifs/` | Textes banals, logo en image, scan sans marquage | aucun marquage |
| `pieges/` | PDF corrompu, fichier vide, verrou Word `~$`, `.txt`, deux marquages, sous-dossier profond | 2 erreurs, 2 ignorés, 2 marqués |

Résultat attendu sur l'ensemble : **24 fichiers analysés, 17 marqués, 2 erreurs**.

Les fichiers dont le nom contient « tampon », « scan » ou « image » ne sont détectés que si la lecture des images est activée.

Le jeu complet (environ 350 fichiers) se génère avec `tools/testgen/gen_tests.py`.
