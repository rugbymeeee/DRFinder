"""Ajoute à testdata/echantillon/niveaux/ les cas des niveaux de confidentialité
industrielle (C1 à C3), des anciennes mentions et des pièges associés.
Léger : 8 petits fichiers texte, aucune image."""
import os, sys
sys.path.insert(0, os.path.dirname(__file__))
from gen_tests import make_pdf, make_docx, text_page, body

OUT = os.path.join(os.path.dirname(__file__), "..", "..", "testdata", "echantillon", "niveaux")
os.makedirs(OUT, exist_ok=True)
p = lambda name: os.path.join(OUT, name)

# Doivent être signalés
make_docx(p("C2_en-tete.docx"), body("fr"), header="Projet Atlas — C2")
make_pdf(p("C3_annonce.pdf"), [text_page(body("fr"), top="Confidentialité : C3")])
make_pdf(p("C1_usage_interne.pdf"), [text_page(body("fr"), top="C1 – Usage interne")])
make_pdf(p("C2_seul_sur_sa_ligne.pdf"), [text_page(body("fr"), top="C2")])
make_docx(p("SECRET_et_C3.docx"), body("fr"), header="SECRET", footer="Niveau C3")
make_docx(p("TSD_ancienne_mention.docx"), body("fr"), header="TRÈS SECRET DÉFENSE")
# Ne doivent pas l'être
make_docx(p("negatif_annexe_C2.docx"), ["Voir l'annexe C2 du contrat, réf. C1-2024."] + body("fr"),
          header="Réf. C1-2024")
make_pdf(p("negatif_C0_public.pdf"), [text_page(body("fr"), top="C0 – Public")])
print("ok :", os.path.normpath(OUT))
