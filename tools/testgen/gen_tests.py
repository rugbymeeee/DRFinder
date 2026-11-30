"""Génère un jeu de test FR/EN pour DRFinder dans ~/Downloads/DRFinder_tests."""
import io, os, csv, random, subprocess
from docx import Document
from docx.shared import Inches, Pt
from docx.oxml import parse_xml
from PIL import Image, ImageDraw, ImageFont, ImageFilter

random.seed(42)
OUT = os.path.expanduser("~/Downloads/DRFinder_tests")
FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
FONT_R = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
manifest = []

LOREM_FR = ["Le présent rapport décrit l'architecture du système d'information.",
            "La réunion du comité de pilotage s'est tenue le 12 mars.",
            "Les mesures de sécurité ont été validées par le responsable.",
            "La secrétaire générale a transmis le compte-rendu aux équipes.",
            "Le budget prévisionnel sera présenté lors du prochain trimestre."]
LOREM_EN = ["This report describes the information system architecture.",
            "The steering committee meeting was held on March 12.",
            "Security measures were approved by the program manager.",
            "The secretary forwarded the minutes to all teams.",
            "The forecast budget will be presented next quarter."]

def body(lang, n=6):
    src = LOREM_FR if lang == "fr" else LOREM_EN
    return [random.choice(src) for _ in range(n)]

def add(path, lang, expected, kind):
    manifest.append({"fichier": path, "langue": lang, "attendu": expected or "AUCUN", "type": kind})

# ---------- images ----------
def stamp(text, color="red", size=56, angle=0, blur=0, noise=False, border=True):
    f = ImageFont.truetype(FONT, size)
    w = int(f.getlength(text)) + 80
    im = Image.new("RGB", (w, size + 80), "white")
    d = ImageDraw.Draw(im)
    if border:
        d.rectangle([6, 6, w - 6, size + 74], outline=color, width=6)
    d.text((40, 36), text, fill=color, font=f)
    if angle:
        im = im.rotate(angle, expand=True, fillcolor="white")
    if blur:
        im = im.filter(ImageFilter.GaussianBlur(blur))
    if noise:
        px = im.load()
        for _ in range(im.size[0] * im.size[1] // 40):
            px[random.randrange(im.size[0]), random.randrange(im.size[1])] = (120, 120, 120)
    return im

def scan_page(lines, marking=None, pos="top", angle=0, lang="fr"):
    """Page A4 à 150 dpi façon scan."""
    im = Image.new("RGB", (1240, 1754), "white")
    d = ImageDraw.Draw(im)
    f = ImageFont.truetype(FONT_R, 28)
    y = 300
    for l in lines:
        d.text((120, y), l, fill="black", font=f); y += 60
    if marking:
        s = stamp(marking, color="black" if pos != "stamp" else "red", size=52, angle=angle)
        x = (1240 - s.size[0]) // 2
        yy = {"top": 60, "bottom": 1600, "stamp": 900}[pos]
        im.paste(s, (max(0, x), yy))
    return im

def jpeg_bytes(im, q=80):
    b = io.BytesIO(); im.convert("RGB").save(b, "JPEG", quality=q); return b.getvalue()

def png_bytes(im):
    b = io.BytesIO(); im.save(b, "PNG"); return b.getvalue()


def png_to_pdf(im, path, comp="jpeg", mono=False):
    """Convertit une image en PDF « scanné ». Nom temporaire neutre : ImageMagick
    recopie le nom du fichier dans /Title, ce qui ferait détecter le marquage
    par les métadonnées au lieu de l'image."""
    d = os.path.dirname(path)
    tmp_png, tmp_pdf = os.path.join(d, "_tmp_page.png"), os.path.join(d, "_tmp_page.pdf")
    im.save(tmp_png)
    subprocess.run(["magick", tmp_png] + (["-monochrome"] if mono else []) +
                   ["-density", "150", "-quality", "75", "-compress", comp, tmp_pdf], check=True)
    os.remove(tmp_png)
    os.replace(tmp_pdf, path)

# ---------- PDF minimal (texte WinAnsi + images JPEG) ----------
def esc(s):
    return s.replace("\\", "\\\\").replace("(", "\\(").replace(")", "\\)").encode("cp1252", "replace")

def make_pdf(path, pages, info=None):
    """pages: liste de dicts {lines:[(x,y,size,text)], images:[(jpeg,w,h,x,y,dw,dh)]}"""
    objs = []
    def new(o): objs.append(o); return len(objs)
    cat = new(None); pg = new(None)
    font = new(b"<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>")
    kids = []
    for p in pages:
        xo = {}
        for i, (jpg, w, h, *_ ) in enumerate(p.get("images", [])):
            xo[f"Im{i}"] = new(b"<</Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceRGB/BitsPerComponent 8/Filter/DCTDecode/Length %d>>stream\n" % (w, h, len(jpg)) + jpg + b"\nendstream")
        c = b""
        for i, (jpg, w, h, x, y, dw, dh) in enumerate(p.get("images", [])):
            c += b"q %d 0 0 %d %d %d cm /Im%d Do Q\n" % (dw, dh, x, y, i)
        for (x, y, sz, t) in p.get("lines", []):
            c += b"BT /F1 %d Tf %d %d Td (" % (sz, x, y) + esc(t) + b") Tj ET\n"
        cs = new(b"<</Length %d>>stream\n" % len(c) + c + b"\nendstream")
        xs = b"".join(b"/%s %d 0 R" % (k.encode(), v) for k, v in xo.items())
        kids.append(new(b"<</Type/Page/Parent %d 0 R/MediaBox[0 0 595 842]/Contents %d 0 R/Resources<</Font<</F1 %d 0 R>>/XObject<<%s>>>>>>" % (pg, cs, font, xs)))
    objs[cat - 1] = b"<</Type/Catalog/Pages %d 0 R>>" % pg
    objs[pg - 1] = b"<</Type/Pages/Kids[%s]/Count %d>>" % (b" ".join(b"%d 0 R" % k for k in kids), len(kids))
    inforef = b""
    if info:
        inforef = b"/Info %d 0 R" % new(b"<<" + b"".join(b"/%s (" % k.encode() + esc(v) + b")" for k, v in info.items()) + b">>")
    out = b"%PDF-1.4\n%\xe2\xe3\xcf\xd3\n"; offs = []
    for i, o in enumerate(objs, 1):
        offs.append(len(out)); out += b"%d 0 obj\n" % i + o + b"\nendobj\n"
    x = len(out)
    out += b"xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1) + b"".join(b"%010d 00000 n \n" % o for o in offs)
    out += b"trailer<</Size %d/Root %d 0 R%s>>\nstartxref\n%d\n%%%%EOF\n" % (len(objs) + 1, cat, inforef, x)
    open(path, "wb").write(out)

def text_page(lines, top=None, bottom=None, extra=None):
    L = []
    if top: L.append((200, 800, 16, top))
    y = 740
    for l in lines: L.append((60, y, 11, l)); y -= 20
    if extra: L.append((60, y - 20, 11, extra))
    if bottom: L.append((200, 30, 14, bottom))
    return {"lines": L}

# ---------- DOCX ----------
def make_docx(path, paras, header=None, footer=None, split=None, header_img=None, body_img=None,
              watermark=None, table=None, core=None, footnote_like=None):
    doc = Document()
    sec = doc.sections[0]
    if header: sec.header.paragraphs[0].text = header
    if footer: sec.footer.paragraphs[0].text = footer
    if header_img is not None:
        b = io.BytesIO(png_bytes(header_img)); sec.header.add_paragraph().add_run().add_picture(b, width=Inches(3))
    if split:
        p = doc.add_paragraph();
        for part in split: r = p.add_run(part); r.bold = True
    for t in paras: doc.add_paragraph(t)
    if table:
        tb = doc.add_table(rows=len(table), cols=len(table[0]))
        for i, row in enumerate(table):
            for j, v in enumerate(row): tb.cell(i, j).text = v
    if body_img is not None:
        b = io.BytesIO(png_bytes(body_img)); doc.add_paragraph().add_run().add_picture(b, width=Inches(4))
    if footnote_like: doc.add_paragraph(footnote_like).runs[0].font.size = Pt(7)
    if watermark:
        hp = sec.header.paragraphs[0]
        hp._p.append(parse_xml(
            '<w:r xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" '
            'xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office">'
            '<w:pict><v:shape id="PowerPlusWaterMarkObject" type="#_x0000_t136" '
            'style="position:absolute;width:468pt;height:117pt;rotation:315;z-index:-251654144" fillcolor="silver" stroked="f">'
            f'<v:textpath style="font-family:&quot;Calibri&quot;;font-size:1pt" string="{watermark}"/></v:shape></w:pict></w:r>'))
    if core:
        for k, v in core.items(): setattr(doc.core_properties, k, v)
    doc.save(path)

# =====================================================================
def gen(lang):
    M = {  # (marquage écrit, libellé attendu)
        "fr": [("DIFFUSION RESTREINTE", "DIFFUSION RESTREINTE"), ("CONFIDENTIEL DÉFENSE", "CONFIDENTIEL DEFENSE"),
               ("SECRET DÉFENSE", "SECRET DEFENSE"), ("TRÈS SECRET", "TRES SECRET"), ("CONFIDENTIEL", "CONFIDENTIEL"),
               ("SPÉCIAL FRANCE", "SPECIAL FRANCE"), ("NON PROTÉGÉ", "NON PROTEGE"), ("Diffusion Restreinte", "DIFFUSION RESTREINTE")],
        "en": [("RESTRICTED", "RESTRICTED"), ("CONFIDENTIAL", "CONFIDENTIAL"), ("SECRET", "SECRET"), ("TOP SECRET", "TOP SECRET"),
               ("NATO RESTRICTED", "NATO/UE RESTRICTED"), ("EU CONFIDENTIAL", "NATO/UE RESTRICTED"),
               ("OFFICIAL-SENSITIVE", "OFFICIAL SENSITIVE"), ("For Official Use Only", "FOUO")],
    }[lang]
    base = os.path.join(OUT, lang)
    for sub in ["docx_texte", "docx_image", "pdf_texte", "pdf_scan", "pdf_mixte", "negatifs", "pieges"]:
        os.makedirs(os.path.join(base, sub), exist_ok=True)
    P = lambda sub, name: os.path.join(base, sub, name)
    rel = lambda p: os.path.relpath(p, OUT)

    for i, (mk, lab) in enumerate(M, 1):
        slug = lab.lower().replace(" ", "_").replace("/", "_")
        # DOCX texte : corps, en-tête, pied, filigrane, tableau, runs coupés, propriétés
        variants = [
            ("corps", dict(paras=[mk] + body(lang))),
            ("entete", dict(paras=body(lang), header=mk)),
            ("pied", dict(paras=body(lang), footer=mk)),
            ("filigrane", dict(paras=body(lang), watermark=mk)),
            ("tableau", dict(paras=body(lang, 3), table=[["Classification", mk], ["Ref", "2026-%03d" % i]])),
            ("runs_coupes", dict(paras=body(lang), split=[mk[:3], mk[3:len(mk)//2+1], mk[len(mk)//2+1:]])),
            ("proprietes", dict(paras=body(lang), core={"subject": mk, "keywords": mk})),
        ]
        for vname, kw in variants:
            p = P("docx_texte", f"{i:02d}_{slug}_{vname}.docx"); make_docx(p, **kw); add(rel(p), lang, lab, f"docx texte ({vname})")
        # DOCX image
        p = P("docx_image", f"{i:02d}_{slug}_tampon_entete.docx"); make_docx(p, body(lang), header_img=stamp(mk)); add(rel(p), lang, lab, "docx image en-tête")
        p = P("docx_image", f"{i:02d}_{slug}_tampon_incline.docx"); make_docx(p, body(lang), body_img=stamp(mk, angle=12)); add(rel(p), lang, lab, "docx image tampon incliné 12°")
        p = P("docx_image", f"{i:02d}_{slug}_tampon_flou.docx"); make_docx(p, body(lang), body_img=stamp(mk, blur=1.2, noise=True, color="darkred")); add(rel(p), lang, lab, "docx image floue + bruit")
        # PDF texte
        p = P("pdf_texte", f"{i:02d}_{slug}_entete.pdf"); make_pdf(p, [text_page(body(lang, 20), top=mk, bottom=mk)]); add(rel(p), lang, lab, "pdf texte en-tête/pied")
        pages = [text_page(body(lang, 25)) for _ in range(4)] + [text_page(body(lang, 10), extra=mk)]
        p = P("pdf_texte", f"{i:02d}_{slug}_page5.pdf"); make_pdf(p, pages); add(rel(p), lang, lab, "pdf texte, marquage page 5 seulement")
        p = P("pdf_texte", f"{i:02d}_{slug}_metadonnees.pdf"); make_pdf(p, [text_page(body(lang, 15))], info={"Title": "Rapport", "Subject": mk}); add(rel(p), lang, lab, "pdf métadonnées seulement")
        # PDF scan (JPEG / Flate / G4)
        page = scan_page(body(lang, 12), mk, "top", lang=lang)
        for comp, ext in [("jpeg", "jpg"), ("zip", "flate"), ("group4", "g4")]:
            p = P("pdf_scan", f"{i:02d}_{slug}_scan_{ext}.pdf")
            png_to_pdf(page, p, comp, mono=(comp == "group4"))
            add(rel(p), lang, lab, f"pdf scanné ({comp})")
        p = P("pdf_scan", f"{i:02d}_{slug}_scan_tampon_incline.pdf")
        png_to_pdf(scan_page(body(lang, 12), mk, "stamp", angle=-15), p)
        add(rel(p), lang, lab, "pdf scanné, tampon rouge incliné -15°")
        # PDF mixte : texte normal + tampon image
        s = stamp(mk); j = jpeg_bytes(s)
        p = P("pdf_mixte", f"{i:02d}_{slug}_texte_plus_tampon.pdf")
        make_pdf(p, [dict(text_page(body(lang, 20)), images=[(j, s.size[0], s.size[1], 150, 760, 300, int(300 * s.size[1] / s.size[0]))])])
        add(rel(p), lang, lab, "pdf texte + tampon image")

    # ---- négatifs : aucun marquage attendu
    neg_txt = {"fr": ["La secrétaire a rédigé le compte-rendu.", "Rapport public, diffusion libre.",
                      "Le secret de la réussite est la persévérance.", "Les données confidentielles des clients sont protégées par le RGPD.",
                      "Restaurant ouvert le dimanche.", "Dr. Martin consultera mardi."],
               "en": ["The secretary wrote the minutes.", "Public report, unrestricted distribution.",
                      "The secret to success is persistence.", "Unrestricted access is granted to all staff.",
                      "Dr. Smith will attend on Tuesday.", "Confidentiality agreements are handled by HR."]}[lang]
    for k in range(10):
        p = P("negatifs", f"neg_{k:02d}.docx"); make_docx(p, body(lang) + [random.choice(neg_txt)]); add(rel(p), lang, "", "négatif docx")
        p = P("negatifs", f"neg_{k:02d}.pdf"); make_pdf(p, [text_page(body(lang, 20), extra=random.choice(neg_txt))]); add(rel(p), lang, "", "négatif pdf")
    p = P("negatifs", "neg_scan.pdf"); png_to_pdf(scan_page(body(lang, 15)), p); add(rel(p), lang, "", "négatif pdf scanné")
    p = P("negatifs", "neg_logo.docx"); make_docx(p, body(lang), header_img=stamp("ACME CORP", color="navy")); add(rel(p), lang, "", "négatif docx avec logo image")

    # ---- pièges
    p = P("pieges", "corrompu.pdf"); open(p, "wb").write(b"%PDF-1.4\n garbage"); add(rel(p), lang, "ERREUR", "pdf corrompu")
    p = P("pieges", "corrompu.docx"); open(p, "wb").write(b"PK\x03\x04 not a zip"); add(rel(p), lang, "ERREUR", "docx corrompu")
    p = P("pieges", "vide.pdf"); open(p, "wb").write(b""); add(rel(p), lang, "ERREUR", "fichier vide")
    p = P("pieges", "~$verrou.docx"); open(p, "wb").write(b"lock"); add(rel(p), lang, "IGNORE", "fichier verrou Word (ignoré)")
    p = P("pieges", "notes.txt"); open(p, "w").write(M[0][0]); add(rel(p), lang, "IGNORE", "format non supporté")
    p = P("pieges", "MAJUSCULE.PDF"); make_pdf(p, [text_page(body(lang), top=M[0][0])]); add(rel(p), lang, M[0][1], "extension en majuscules")
    p = P("pieges", "nom avec espaces & accents é.docx"); make_docx(p, [M[1][0]]); add(rel(p), lang, M[1][1], "nom de fichier exotique")
    big = [text_page(body(lang, 30)) for _ in range(150)] + [text_page(body(lang, 5), bottom=M[0][0])]
    p = P("pieges", "gros_151_pages.pdf"); make_pdf(p, big); add(rel(p), lang, M[0][1], "pdf 151 pages, marquage dernière page")
    p = P("pieges", "plusieurs_marquages.docx"); make_docx(p, body(lang), header=M[0][0], footer=M[1][0]); add(rel(p), lang, M[0][1] + " + " + M[1][1], "deux marquages")
    os.makedirs(P("pieges", "sous/dossier/profond"), exist_ok=True)
    p = P("pieges", "sous/dossier/profond/cache.docx"); make_docx(p, body(lang), footer=M[0][0]); add(rel(p), lang, M[0][1], "sous-dossier profond")

if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    for lang in ("fr", "en"):
        gen(lang)
    with open(os.path.join(OUT, "attendus.csv"), "w", newline="", encoding="utf-8-sig") as f:
        w = csv.DictWriter(f, fieldnames=["fichier", "langue", "attendu", "type"], delimiter=";")
        w.writeheader(); w.writerows(manifest)
    print(len(manifest), "fichiers ->", OUT)
