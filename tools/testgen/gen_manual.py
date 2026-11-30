"""Ajoute des tampons « posés à la main » par-dessus le texte au jeu de test."""
import io, os, csv, random, sys
sys.path.insert(0, os.path.dirname(__file__))
from PIL import Image, ImageDraw, ImageFont, ImageFilter, ImageChops
import gen_tests as G  # réutilise make_pdf, make_docx, body, scan_page...

random.seed(7)
OUT = G.OUT
FONT = G.FONT
rows = []

def hand_stamp(text, color, angle, size=60, ink=0.75, double=False):
    """Tampon encreur réaliste : encre irrégulière, bords flous, transparent (RGBA)."""
    f = ImageFont.truetype(FONT, size)
    w = int(f.getlength(text)) + 90
    h = size + 90
    mask = Image.new("L", (w, h), 0)
    d = ImageDraw.Draw(mask)
    d.rounded_rectangle([8, 8, w - 8, h - 8], radius=14, outline=255, width=7)
    if double:
        d.rounded_rectangle([20, 20, w - 20, h - 20], radius=10, outline=255, width=3)
    d.text((45, 42), text, fill=255, font=f)
    # encre irrégulière : on retire des taches aléatoires + gradient (pression inégale)
    noise = Image.effect_noise((w, h), 90).filter(ImageFilter.GaussianBlur(2))
    holes = noise.point(lambda v: 255 if v > 128 + (1 - ink) * 120 else 0)
    mask = ImageChops.multiply(mask, holes.point(lambda v: 255 - v // 2))
    grad = Image.linear_gradient("L").resize((w, h)).point(lambda v: 255 - int(v * (1 - ink)))
    mask = ImageChops.multiply(mask, grad).filter(ImageFilter.GaussianBlur(0.8))
    st = Image.new("RGBA", (w, h), color + (0,))
    st.putalpha(mask.point(lambda v: int(v * 0.85)))  # légère transparence
    return st.rotate(angle, expand=True, resample=Image.BICUBIC)

def page_with_stamp(lang, text, color, angle, ink, where, double=False, dense=True):
    im = Image.new("RGB", (1240, 1754), "white")
    d = ImageDraw.Draw(im)
    f = ImageFont.truetype(G.FONT_R, 26)
    lines = G.body(lang, 40 if dense else 12)
    y = 120
    for l in lines:
        d.text((90, y), l, fill=(25, 25, 25), font=f); y += 38
    st = hand_stamp(text, color, angle, ink=ink, double=double)
    x = {"centre": (1240 - st.size[0]) // 2, "gauche": 60, "droite": 1240 - st.size[0] - 60}[where]
    yy = random.randint(300, 1200)
    im.paste(st, (max(0, x), yy), st)
    # aspect scan : léger flou + grain
    im = im.filter(ImageFilter.GaussianBlur(0.6))
    return im

def save_scan_pdf(im, path, comp="jpeg"):
    G.png_to_pdf(im, path, comp)

COLORS = {"rouge": (200, 20, 30), "bleu": (25, 50, 190), "violet": (110, 30, 140), "noir": (15, 15, 15)}
MARKS = {"fr": [("DIFFUSION RESTREINTE", "DIFFUSION RESTREINTE"), ("CONFIDENTIEL DÉFENSE", "CONFIDENTIEL DEFENSE"),
                ("CONFIDENTIEL", "CONFIDENTIEL"), ("TRÈS SECRET", "TRES SECRET")],
         "en": [("RESTRICTED", "RESTRICTED"), ("CONFIDENTIAL", "CONFIDENTIAL"), ("TOP SECRET", "TOP SECRET"),
                ("NATO RESTRICTED", "NATO/UE RESTRICTED")]}

for lang in ("fr", "en"):
    d = os.path.join(OUT, lang, "tampon_manuel"); os.makedirs(d, exist_ok=True)
    for i, (mk, lab) in enumerate(MARKS[lang], 1):
        slug = lab.lower().replace(" ", "_").replace("/", "_")
        for cname, col in COLORS.items():
            for (angle, ink, where, dbl) in [(-8, 0.85, "centre", False), (17, 0.65, "droite", True), (-25, 0.55, "gauche", False)]:
                p = os.path.join(d, f"{i:02d}_{slug}_{cname}_{angle:+d}deg_encre{int(ink*100)}.pdf")
                save_scan_pdf(page_with_stamp(lang, mk, col, angle, ink, where, dbl), p)
                rows.append({"fichier": os.path.relpath(p, OUT), "langue": lang, "attendu": lab,
                             "type": f"tampon manuel {cname} sur texte"})
        # DOCX : photo de page tamponnée insérée dans un document
        im = page_with_stamp(lang, mk, COLORS["rouge"], 10, 0.7, "centre")
        p = os.path.join(d, f"{i:02d}_{slug}_photo_page.docx")
        G.make_docx(p, G.body(lang, 2), body_img=im.resize((620, 877)))
        rows.append({"fichier": os.path.relpath(p, OUT), "langue": lang, "attendu": lab, "type": "tampon manuel photo dans docx"})
        # PDF texte (vrai texte) + tampon scanné posé dessus, en image transparente
        st = hand_stamp(mk, COLORS["bleu"], -12, ink=0.7)
        bg = Image.new("RGB", st.size, "white"); bg.paste(st, (0, 0), st)
        j = G.jpeg_bytes(bg)
        pg = G.text_page(G.body(lang, 30))
        pg["images"] = [(j, bg.size[0], bg.size[1], 140, 420, 320, int(320 * bg.size[1] / bg.size[0]))]
        p = os.path.join(d, f"{i:02d}_{slug}_texte_numerique_tampon_image.pdf")
        G.make_pdf(p, [pg])
        rows.append({"fichier": os.path.relpath(p, OUT), "langue": lang, "attendu": lab, "type": "tampon manuel image sur pdf texte"})
    # négatif : tampon de couleur sans marquage (« REÇU LE », « APPROVED »)
    for k, t in enumerate(["REÇU LE 12 MARS", "COPIE CONFORME"] if lang == "fr" else ["RECEIVED", "APPROVED"]):
        p = os.path.join(d, f"neg_{k}_tampon_neutre.pdf")
        save_scan_pdf(page_with_stamp(lang, t, COLORS["rouge"], -10, 0.75, "centre"), p)
        rows.append({"fichier": os.path.relpath(p, OUT), "langue": lang, "attendu": "AUCUN", "type": "tampon manuel neutre (négatif)"})

man = os.path.join(OUT, "attendus.csv")
old = [r for r in csv.DictReader(open(man, encoding="utf-8-sig"), delimiter=";") if "/tampon_manuel/" not in r["fichier"]]
with open(man, "w", newline="", encoding="utf-8-sig") as f:
    w = csv.DictWriter(f, fieldnames=["fichier", "langue", "attendu", "type"], delimiter=";")
    w.writeheader(); w.writerows(old + rows)
print(len(rows), "fichiers ajoutés")
