# Échantillon de test

Ce dossier contient 34 documents pour vérifier DRFinder en quelques secondes (1,5 Mo). Le résultat attendu de chaque fichier, avec son niveau, est dans `attendus.csv`.

| Dossier | Contenu | Attendu |
|---|---|---|
| `fr/`, `en/` | Marquages écrits en texte (corps, en-tête, pied de page, filigrane, page 5) et marquages en image (tampons, scans, tampon incliné) | 15 fichiers marqués |
| `niveaux/` | Confidentialité industrielle C1 à C3, Secret avec C3, ancienne mention Très Secret Défense, pièges « annexe C2 » et « C0 – Public » | 6 marqués, 2 sans marquage |
| `negatifs/` | Textes banals, logo en image, scan sans marquage | aucun marquage |
| `pieges/` | PDF corrompu, fichier vide, verrou Word `~$`, `.txt`, deux marquages, sous-dossier profond | 2 erreurs, 2 ignorés, 2 marqués |

Sur l'ensemble, le résultat attendu est de **32 fichiers analysés, dont 23 marqués, 7 sans marquage et 2 en erreur**.

Les fichiers dont le nom contient « tampon », « scan » ou « image » ne sont détectés que si la lecture des images est activée.

- `tools/testgen/gen_niveaux.py` régénère les fichiers de `niveaux/`.
- `tools/testgen/gen_tests.py` génère le jeu complet (environ 350 fichiers).
