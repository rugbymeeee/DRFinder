"""Crée testdata/echantillon/archives/ : documents de l'échantillon rangés dans
des archives (zip, zip imbriqué, 7z, tar.gz, rar), dont deux protégées par mot
de passe. Nécessite la commande 7z (p7zip). Léger : quelques Ko."""
import io, os, struct, subprocess, sys, tarfile, tempfile, zipfile, zlib

HERE = os.path.dirname(os.path.abspath(__file__))
ECH = os.path.normpath(os.path.join(HERE, "..", "..", "testdata", "echantillon"))
OUT = os.path.join(ECH, "archives")
os.makedirs(OUT, exist_ok=True)
src = lambda rel: open(os.path.join(ECH, rel), "rb").read()
out = lambda name: os.path.join(OUT, name)
for f in os.listdir(OUT):
    os.remove(out(f))


def zip_bytes(entries):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_DEFLATED) as z:
        for name, data in entries:
            z.writestr(name, data)
    return b.getvalue()


def seven(archive, files, *opts):
    """7z a <archive> <fichiers> (fichiers écrits dans un dossier temporaire)."""
    with tempfile.TemporaryDirectory() as d:
        names = []
        for name, data in files:
            p = os.path.join(d, name)
            os.makedirs(os.path.dirname(p), exist_ok=True)
            open(p, "wb").write(data)
            names.append(name)
        subprocess.run(["7z", "a", "-bd", "-bso0", *opts, os.path.abspath(archive), *names], cwd=d, check=True)


def vint(n):
    """Entier de taille variable du format RAR5."""
    o = bytearray()
    while True:
        b = n & 0x7F
        n >>= 7
        o.append(b | (0x80 if n else 0))
        if not n:
            return bytes(o)


def rar5_header(htype, hflags, body, data_size=None):
    fields = vint(htype) + vint(hflags) + (vint(data_size) if data_size is not None else b"") + body
    sized = vint(len(fields)) + fields
    return struct.pack("<I", zlib.crc32(sized)) + sized


def rar5_stored(name, data):
    """Archive RAR5 minimale, fichier « stocké » (sans compression)."""
    sig = b"Rar!\x1a\x07\x01\x00"
    main = rar5_header(1, 0, vint(0))
    nm = name.encode()
    body = (vint(0x0004) + vint(len(data)) + vint(0x20) + struct.pack("<I", zlib.crc32(data))
            + vint(0) + vint(0) + vint(len(nm)) + nm)  # CRC présent, méthode 0 (stockage), Windows
    fileh = rar5_header(2, 0x0002, body, data_size=len(data))
    end = rar5_header(5, 0, vint(0))
    return sig + main + fileh + data + end


dr = src("fr/DR_texte_corps.docx")
clean = src("negatifs/fr_sans_marquage_1.docx")
c3 = src("niveaux/C3_annonce.pdf")
sc3 = src("niveaux/SECRET_et_C3.docx")
sd = src("fr/SD_page5.pdf")
c2 = src("niveaux/C2_seul_sur_sa_ligne.pdf")

# 1. zip : un document marqué, un sans marquage, un .txt ignoré
open(out("dossier_projet.zip"), "wb").write(zip_bytes([
    ("projet/note_DR.docx", dr), ("projet/compte_rendu.docx", clean), ("projet/lisezmoi.txt", b"texte")]))
# 2. zip dans un zip
open(out("imbrique.zip"), "wb").write(zip_bytes([
    ("lot/interne.zip", zip_bytes([("C3_annonce.pdf", c3)]))]))
# 3. 7z
seven(out("secret.7z"), [("SECRET_et_C3.docx", sc3)])
# 4. tar.gz
with tarfile.open(out("rapport.tar.gz"), "w:gz") as t:
    ti = tarfile.TarInfo("rapport/SD_page5.pdf"); ti.size = len(sd)
    t.addfile(ti, io.BytesIO(sd))
# 5. zip protégé : la liste est lisible, le contenu non
seven(out("protege.zip"), [("confidentiel.docx", dr)], "-tzip", "-pdrfinder")
# 6. 7z entièrement chiffré (noms compris)
seven(out("protege.7z"), [("confidentiel.docx", dr)], "-pdrfinder", "-mhe=on")
# 7. rar (RAR5, stocké)
open(out("note.rar"), "wb").write(rar5_stored("C2_seul_sur_sa_ligne.pdf", c2))
# 8. archive sans document analysable
open(out("sans_document.zip"), "wb").write(zip_bytes([("notes.txt", b"rien")]))
print("ok :", OUT, sorted(os.listdir(OUT)))
