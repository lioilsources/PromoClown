"""Banan, the dim-witted sidekick, and a sample decision dialogue with Sasek."""
import importlib.util, html
spec = importlib.util.spec_from_file_location("grimasy", "grimasy.py"); g = importlib.util.module_from_spec(spec); spec.loader.exec_module(g)
INK, RED, TEAL, GOLD, eye_, prop = g.INK, g.RED, g.TEAL, g.GOLD, g.eye, g.prop
YEL, YEL2, FLESH = "#FFD93B", "#F2BE1A", "#FFF6D8"
FONT = 'font-family="DejaVu Sans, Arial, sans-serif"'
st = f'stroke="{INK}" stroke-width="5" stroke-linejoin="round" stroke-linecap="round"'

def at(s, dx, dy, k=1): return f'<g transform="translate({dx} {dy}) scale({k})">{s}</g>'
def eye(x, y, kind, look=(0, 0), r=20): return at(eye_(0, kind, look, r), x, y - 214)
def brow(x, y, tilt=0): return f'<path d="M{x-19} {y+tilt}Q{x} {y-9} {x+19} {y-tilt}" fill="none" stroke="{INK}" stroke-width="8" stroke-linecap="round"/>'
def tooth(x, y): return f'<path d="M{x-8} {y}V{y+15}H{x+8}V{y}Z" fill="#fff" stroke="{INK}" stroke-width="4" stroke-linejoin="round"/>'

def body():
    return (f'<path d="M116 262C108 160 116 74 176 46C188 40 204 40 212 50C262 92 262 170 246 262Z" fill="{FLESH}" {st}/>'
            f'<path d="M178 46C186 34 206 34 212 50Q196 60 178 46Z" fill="#7A4A1E" {st}/>'
            f'<path d="M108 250C104 330 140 380 190 384C236 378 262 322 254 250Q180 282 108 250Z" fill="{YEL}" {st}/>'
            f'<path d="M116 246C70 238 40 282 34 338C78 332 112 306 126 268Z" fill="{YEL}" {st}/>'
            f'<path d="M246 246C292 238 322 282 328 338C284 332 250 306 236 268Z" fill="{YEL}" {st}/>'
            f'<path d="M146 256C144 306 164 336 182 350C200 334 220 304 216 256Q180 270 146 256Z" fill="{YEL2}" {st}/>'
            + g.bell(34, 342, 10) + g.bell(328, 342, 10) + g.bell(182, 354, 10)
            + f'<path d="M128 330q10 20 24 30M236 330q-8 18 -20 28" fill="none" stroke="#B98508" stroke-width="5" stroke-linecap="round"/>')

cheeks = '<circle cx="130" cy="196" r="11" fill="#F9B48C"/><circle cx="232" cy="196" r="11" fill="#F9B48C"/>'
def bulb(): return (f'<circle cx="312" cy="84" r="26" fill="#FFF0A0" {st}/><path d="M302 112h20M304 122h16" {st} fill="none"/>'
                    f'<path d="M312 40V28M352 84h12M341 54l9 -9M341 114l9 9" {st} fill="none"/>')
B = {
 "nechape":  ("nechápe",    -4, brow(150,112,-4)+brow(212,98,4)+eye(150,146,"open",(8,3),23)+eye(210,140,"open",(-7,5),17)+f'<path d="M150 200Q184 216 216 196Q210 236 182 236Q156 236 150 200Z" fill="{INK}" {st}/>'+tooth(172,207)+f'<path d="M188 226q14 -12 22 0v18a11 11 0 0 1 -22 0Z" fill="#F2798F" {st}/>', at(prop("q"),0,-60)),
 "napad":    ("má nápad",    3, brow(148,102)+brow(212,102)+eye(148,146,"open",(5,-7),23)+eye(212,146,"open",(5,-7),23)+f'<path d="M134 194Q182 212 228 194Q222 242 182 242Q140 242 134 194Z" fill="{RED}" {st}/>'+tooth(174,205)+tooth(192,205), bulb()),
 "souhlasi": ("souhlasí",    0, brow(148,106)+brow(212,106)+eye(148,148,"happy")+eye(212,148,"happy")+f'<path d="M144 200Q182 238 220 200" fill="none" stroke="{INK}" stroke-width="8" stroke-linecap="round"/>'+tooth(182,220), at(prop("spark"),0,-30)),
 "panikari": ("panikaří",    0, brow(148,100,9)+brow(212,100,-9)+eye(148,146,"pin")+eye(212,146,"pin")+f'<ellipse cx="180" cy="216" rx="24" ry="26" fill="{INK}" {st}/><path d="M164 230q16 -14 32 0q-6 10 -16 10t-16 -10Z" fill="#F2798F"/>', at(prop("drop"),4,-90)+at(prop("drop"),-228,-70)),
 "urazil-se":("urazil se",  -8, brow(148,120,-9)+brow(212,120,9)+eye(148,150,"half",(-9,0))+eye(212,150,"half",(-9,0))+f'<path d="M150 218Q182 190 214 218" fill="none" stroke="{INK}" stroke-width="8" stroke-linecap="round"/><path d="M168 222q14 12 28 0" fill="none" {st}/>', ""),
}
def banan(k):
    _, rot, face, pr = B[k]
    return f'<g transform="rotate({rot} 180 380)"><g data-layer="telo">{body()}</g><g data-layer="liceni">{cheeks}</g><g data-layer="grimasa">{face}</g></g><g data-layer="rekvizita">{pr}</g>'

def bubble(x, y, w, lines, side, fill):
    h = 34 + 34 * len(lines)
    tail = f"M{x+2} {y+h-34}L{x-26} {y+h-8}L{x+30} {y+h-12}Z" if side == "l" else f"M{x+w-2} {y+h-34}L{x+w+26} {y+h-8}L{x+w-30} {y+h-12}Z"
    o = f'<path d="{tail}" fill="{fill}" {st}/><rect x="{x}" y="{y}" width="{w}" height="{h}" rx="22" fill="{fill}" {st}/><path d="{tail}" fill="{fill}"/>'
    for i, l in enumerate(lines):
        o += f'<text x="{x+24}" y="{y+45+i*34}" {FONT} font-size="25" fill="{INK}">{html.escape(l)}</text>'
    return o

W, H = 1080, 1230
o = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}"><rect width="{W}" height="{H}" fill="#FBF3E2"/>'
ROWS = [("napad", ["Apple píše, že nám", "zamkne účet! Klikneme", "na ten odkaz, ne?"], "mysli", ["Odesílatel není Apple.", "Doména je tři dny stará", "a odkaz vede jinam."]),
        ("panikari", ["Takže o účet", "nepřijdeme?"], "hotovo", ["Ne. V App Store Connect", "nic není. Zahoď to", "a odesílatele zablokuj."])]
for n, (bk, bl, ak, al) in enumerate(ROWS):
    y = 24 + n * 356
    o += at(banan(bk), 6, y, .8) + at(g.char(ak, 900 + n), 786, y + 6, .8)
    o += bubble(330, y + 4, 420, bl, "l", "#FFF1A8") + bubble(330, y + 178, 420, al, "r", "#fff")
bx = 60
for t, w, f, c in (("★ Zahodit a blokovat", 440, TEAL, "#fff"), ("Nechat být", 240, "#fff", INK), ("Ukaž mail", 230, "#fff", INK)):
    o += f'<rect x="{bx}" y="752" width="{w}" height="74" rx="18" fill="{f}" {st}/><text x="{bx+w/2}" y="799" {FONT} font-size="27" font-weight="700" text-anchor="middle" fill="{c}">{t}</text>'; bx += w + 25
for i, k in enumerate(B):
    o += at(banan(k), 14 + i * 212, 880, .56) + f'<text x="{14+i*212+101}" y="1150" {FONT} font-size="25" font-weight="700" text-anchor="middle" fill="{INK}">{B[k][0]}</text>'
o += "</svg>"
open("sasek-duo.svg", "w", encoding="utf8").write(o)
