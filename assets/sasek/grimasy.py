"""Sasek the pineapple jester: parametric expression sheet (SVG layers = future face atlas)."""
import math, sys

INK = "#3A1F14"; RED = "#D8323C"; TEAL = "#1E9C97"; GOLD = "#F5B81F"; WHITE = "#FFF8EC"

def bell(x, y, r=12):
    return (f'<g><circle cx="{x:.1f}" cy="{y:.1f}" r="{r}" fill="#FFD24A" stroke="{INK}" stroke-width="4"/>'
            f'<path d="M{x-r*.6:.1f} {y+1:.1f}H{x+r*.6:.1f}" stroke="{INK}" stroke-width="3" stroke-linecap="round"/>'
            f'<circle cx="{x:.1f}" cy="{y+r*.45:.1f}" r="2.6" fill="{INK}"/></g>')

def leaf(side, bx, tipx, tipy, w, fill):
    """Leaf drawn for the right side; side=-1 mirrors it around x=180."""
    cx, cy = (bx + tipx) / 2, tipy - 6
    d = (f'<path d="M{bx-w} 134C{bx-w*.7:.1f} {cy+34:.1f} {cx-w*.4:.1f} {cy:.1f} {tipx} {tipy}'
         f'C{cx+w*1.3:.1f} {cy+40:.1f} {bx+w*1.1:.1f} {cy+62:.1f} {bx+w} 134Z" '
         f'fill="{fill}" stroke="{INK}" stroke-width="5" stroke-linejoin="round"/>')
    if side < 0:
        d = f'<g transform="translate(360 0) scale(-1 1)">{d}</g>'
    return d + bell(tipx if side > 0 else 360 - tipx, tipy)

def crown(droop=0, spread=0):
    d, s = droop, spread
    out = ""
    for bx, tx, ty, w, f in ((214, 296 + s, 84 + d, 20, "#2F8F4E"), (198, 246 + s, 48 + d * .9, 21, "#46B064")):
        out += leaf(-1, bx, tx, ty, w, f) + leaf(1, bx, tx, ty, w, f)
    ty = 24 + d * .8
    return out + (f'<path d="M158 134C156 90 168 40 180 {ty}C192 40 204 90 202 134Z" fill="#6CCB7A" stroke="{INK}" '
                  f'stroke-width="5" stroke-linejoin="round"/>' + bell(180, ty))

def body(uid):
    lines = ""
    for k in range(-9, 16):
        lines += f'<path d="M{k*34-60} 110q70 130 250 270M{k*34+130} 110q-70 130 -250 270"/>'
    nodes = "".join(f'<circle cx="{x}" cy="{y}" r="3.4"/>' for x, y in
                    [(92, 206), (88, 262), (108, 314), (268, 206), (272, 262), (252, 314), (150, 344), (210, 344)])
    ruff = "M88 326"
    for i in range(6):
        x = 88 + i * 30.7
        ruff += f"L{x+15.3:.1f} {362 + 8*math.sin((i+.5)/6*math.pi):.1f}L{x+30.7:.1f} {326 + 10*math.sin((i+1)/6*math.pi):.1f}"
    ruff += "Q180 306 88 326Z"
    bells = "".join(bell(88 + i * 30.7 + 15.3, 366 + 8 * math.sin((i + .5) / 6 * math.pi), 8) for i in (0, 1, 2, 3, 4, 5))
    return (f'<clipPath id="b{uid}"><ellipse cx="180" cy="238" rx="112" ry="118"/></clipPath>'
            f'<ellipse cx="180" cy="238" rx="112" ry="118" fill="{GOLD}"/>'
            f'<g clip-path="url(#b{uid})"><g fill="none" stroke="#C97F10" stroke-width="4">{lines}</g>'
            f'<g fill="#8A5208">{nodes}</g></g>'
            f'<ellipse cx="180" cy="238" rx="112" ry="118" fill="none" stroke="{INK}" stroke-width="6"/>'
            f'<path d="{ruff}" fill="{TEAL}" stroke="{INK}" stroke-width="5" stroke-linejoin="round"/>{bells}')

def makeup():
    dia = lambda x, c: f'<path d="M{x} 164L{x+27} 214L{x} 264L{x-27} 214Z" fill="{c}"/>'
    return (f'<ellipse cx="180" cy="232" rx="88" ry="76" fill="{WHITE}" stroke="{INK}" stroke-width="4"/>'
            + dia(143, TEAL) + dia(217, RED)
            + f'<circle cx="112" cy="250" r="12" fill="#F79A9A"/><circle cx="248" cy="250" r="12" fill="#F79A9A"/>')

def nose(): return f'<circle cx="180" cy="238" r="13" fill="{RED}" stroke="{INK}" stroke-width="4"/><circle cx="176" cy="233" r="3.5" fill="#fff"/>'

def eye(x, kind, look=(0, 0), r=20):
    y = 214
    if kind == "open":
        return (f'<circle cx="{x}" cy="{y}" r="{r}" fill="#fff" stroke="{INK}" stroke-width="5"/>'
                f'<circle cx="{x+look[0]}" cy="{y+look[1]}" r="{r*.48:.1f}" fill="{INK}"/>'
                f'<circle cx="{x+look[0]-3}" cy="{y+look[1]-4}" r="3" fill="#fff"/>')
    if kind == "pin":
        return (f'<circle cx="{x}" cy="{y}" r="{r+4}" fill="#fff" stroke="{INK}" stroke-width="5"/><circle cx="{x}" cy="{y}" r="4.5" fill="{INK}"/>')
    if kind == "half":
        return (f'<path d="M{x-r} {y-2}A{r} {r} 0 0 0 {x+r} {y-2}Z" fill="#fff" stroke="{INK}" stroke-width="5" stroke-linejoin="round"/>'
                f'<circle cx="{x+look[0]}" cy="{y+6}" r="7.5" fill="{INK}"/><path d="M{x-r-3} {y-2}H{x+r+3}" stroke="{INK}" stroke-width="7" stroke-linecap="round"/>')
    p = {"happy": f"M{x-19} {y+8}Q{x} {y-24} {x+19} {y+8}", "sleep": f"M{x-19} {y-2}Q{x} {y+20} {x+19} {y-2}",
         "wink": f"M{x-19} {y+5}Q{x} {y-12} {x+19} {y+5}", "x": f"M{x-14} {y-14}L{x+14} {y+14}M{x+14} {y-14}L{x-14} {y+14}"}[kind]
    return f'<path d="{p}" fill="none" stroke="#fff" stroke-width="16" stroke-linecap="round"/><path d="{p}" fill="none" stroke="{INK}" stroke-width="8" stroke-linecap="round"/>'

def brow(x, dy=0, tilt=0):
    y = 180 + dy
    return f'<path d="M{x-21} {y+tilt}Q{x} {y-10} {x+21} {y-tilt}" fill="none" stroke="{INK}" stroke-width="9" stroke-linecap="round"/>'

def mouth(kind):
    s = f'stroke="{INK}" stroke-width="5" stroke-linejoin="round" stroke-linecap="round"'
    m = {
        "smile": f'<path d="M138 262Q180 302 222 262Q180 282 138 262Z" fill="{RED}" {s}/>',
        "skew": f'<path d="M156 280Q184 284 214 262" fill="none" stroke="{RED}" stroke-width="15" stroke-linecap="round"/><path d="M156 280Q184 284 214 262" fill="none" {s}/>',
        "tongue": f'<path d="M150 268H210" fill="none" stroke="{RED}" stroke-width="16" stroke-linecap="round"/><path d="M150 268H210" fill="none" {s}/><path d="M184 269V286A12 12 0 0 0 208 286V269Z" fill="#F2798F" {s}/>',
        "o": f'<ellipse cx="180" cy="278" rx="17" ry="20" fill="{RED}" {s}/><ellipse cx="180" cy="279" rx="8" ry="11" fill="{INK}"/>',
        "kiss": f'<path d="M188 262q20 4 2 13q20 6 0 15" fill="none" stroke="{RED}" stroke-width="13" stroke-linecap="round" stroke-linejoin="round"/><path d="M188 262q20 4 2 13q20 6 0 15" fill="none" {s}/>',
        "grin": f'<path d="M136 260H224Q218 298 180 298Q142 298 136 260Z" fill="#fff" {s}/><path d="M139 277H221M158 261V292M180 261V297M202 261V292" fill="none" stroke="{INK}" stroke-width="4"/>',
        "laugh": f'<path d="M130 256H230Q226 306 180 306Q134 306 130 256Z" fill="{INK}" stroke="{RED}" stroke-width="9" stroke-linejoin="round"/><path d="M152 290Q180 268 208 290Q196 301 180 301Q164 301 152 290Z" fill="#F2798F"/>',
        "wavy": f'<path d="M134 280q11 -20 23 0t23 0t23 0t23 0" fill="none" stroke="{RED}" stroke-width="15" stroke-linecap="round"/><path d="M134 280q11 -20 23 0t23 0t23 0t23 0" fill="none" {s}/>',
        "snore": f'<ellipse cx="192" cy="277" rx="12" ry="10" fill="{RED}" {s}/>',
        "zip": f'<path d="M136 276H224" fill="none" {s}/><path d="M146 268V284M160 268V284M174 268V284M188 268V284M202 268V284M216 268V284" stroke="{INK}" stroke-width="4" stroke-linecap="round"/>',
    }
    return m[kind]

def prop(kind):
    s = f'stroke="{INK}" stroke-width="5" stroke-linejoin="round" stroke-linecap="round"'
    return {
        None: "",
        "dots": "".join(f'<circle cx="{296+i*17}" cy="{150-i*15}" r="{5+i*2}" fill="{TEAL}" stroke="{INK}" stroke-width="4"/>' for i in range(3)),
        "balls": "".join(f'<circle cx="{x}" cy="{y}" r="13" fill="{c}" {s}/>' for x, y, c in [(28, 190, RED), (40, 120, TEAL), (322, 120, GOLD), (334, 190, RED)]),
        "q": f'<g transform="translate(12 44)"><path d="M300 128q-2 -28 22 -28q24 0 22 22q-1 14 -21 22v13" fill="none" stroke="{INK}" stroke-width="20" stroke-linecap="round"/><path d="M300 128q-2 -28 22 -28q24 0 22 22q-1 14 -21 22v13" fill="none" stroke="{GOLD}" stroke-width="10" stroke-linecap="round"/><circle cx="323" cy="182" r="9" fill="{GOLD}" {s}/></g>',
        "letter": f'<g transform="translate(286 268) rotate(12)"><rect width="66" height="46" rx="5" fill="#fff" {s}/><path d="M3 5L33 27L63 5" fill="none" {s}/></g>',
        "cursor": f'<path d="M296 264L296 322L311 308L322 332L334 326L323 303L342 301Z" fill="#fff" {s}/>',
        "spark": "".join(f'<path d="M{x} {y-15}L{x+5} {y-5}L{x+15} {y}L{x+5} {y+5}L{x} {y+15}L{x-5} {y+5}L{x-15} {y}L{x-5} {y-5}Z" fill="{GOLD}" stroke="{INK}" stroke-width="4" stroke-linejoin="round"/>' for x, y in [(36, 170), (326, 160), (322, 300), (40, 290)]),
        "drop": f'<path d="M298 176q-20 30 0 38q20 -8 0 -38Z" fill="#6FC7F0" {s}/>',
        "zzz": f'<g transform="translate(8 -52)"><path d="M290 150h22l-22 24h22M318 100h28l-28 30h28" fill="none" stroke="{INK}" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/></g>',
        "hand": f'<path d="M322 116L342 124L350 144L342 164L322 172L302 164L294 144L302 124Z" fill="{RED}" {s}/><path d="M308 144H336" stroke="#fff" stroke-width="8" stroke-linecap="round"/>',
    }[kind]

S = {  # state: label, crown(droop,spread), (scale x,y, tilt), face
 "ceka":   ("čeká",      (0,0),   (1,1,0),      brow(143,2)+brow(217,2)+eye(143,"open",(4,2))+eye(217,"open",(4,2)), "smile", None),
 "mysli":  ("myslí",     (0,0),   (1,1,-4),     brow(143,4,4)+brow(217,-12,-4)+eye(143,"half",(5,0))+eye(217,"open",(7,-9)), "skew", "dots"),
 "pracuje":("pracuje",   (4,4),   (1.03,.97,0), brow(143,8,-9)+brow(217,8,9)+eye(143,"open",(5,6),18)+eye(217,"open",(-5,6),18), "tongue", "balls"),
 "pta-se": ("ptá se",    (-4,-4), (.98,1.03,8), brow(143,-13)+brow(217,-13)+eye(143,"open",(0,-2),23)+eye(217,"open",(0,-2),23), "o", "q"),
 "posta":  ("posílá",    (0,0),   (1,1,6),      brow(143,0)+brow(217,6,3)+eye(143,"open",(6,3))+eye(217,"wink"), "kiss", "letter"),
 "klika":  ("kliká",     (0,0),   (1,1,3),      brow(143,0,-2)+brow(217,0,2)+eye(143,"half",(9,0))+eye(217,"half",(9,0)), "grin", "cursor"),
 "hotovo": ("hotovo",    (-6,8),  (1.02,1.02,0),brow(143,-6)+brow(217,-6)+eye(143,"happy")+eye(217,"happy"), "laugh", "spark"),
 "chyba":  ("chyba",     (22,6),  (1.02,.97,-6),brow(143,0,8)+brow(217,0,-8)+eye(143,"x")+eye(217,"x"), "wavy", "drop"),
 "spi":    ("spí",       (46,8),  (1.05,.94,7), eye(143,"sleep")+eye(217,"sleep"), "snore", "zzz"),
 "stop":   ("stop",      (0,-6),  (1,1,0),      brow(143,-12,7)+brow(217,-12,-7)+eye(143,"pin")+eye(217,"pin"), "zip", "hand"),
}

def char(k, uid):
    _, cr, (sx, sy, rot), face, m, pr = S[k]
    return (f'<g transform="translate(180 356) rotate({rot}) scale({sx} {sy}) translate(-180 -356)">'
            f'<g data-layer="koruna">{crown(*cr)}</g><g data-layer="telo">{body(uid)}</g><g data-layer="liceni">{makeup()}</g>'
            f'<g data-layer="grimasa">{face}{mouth(m)}</g><g data-layer="nos">{nose()}</g></g><g data-layer="rekvizita">{prop(pr)}</g>')

def sheet(cols=5, sizes=True):
    ks = list(S); rows = math.ceil(len(ks) / cols); cw, ch = 380, 456
    W = cols * cw; H = rows * ch + (190 if sizes else 0)
    o = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}"><rect width="{W}" height="{H}" fill="#FBF3E2"/>'
    for i, k in enumerate(ks):
        x, y = (i % cols) * cw + 10, (i // cols) * ch + 26
        o += f'<g id="{k}" transform="translate({x} {y})">{char(k, i)}<text x="180" y="418" font-family="DejaVu Sans, Arial, sans-serif" font-weight="700" font-size="27" text-anchor="middle" fill="{INK}">{S[k][0]}</text></g>'
    if sizes:
        y0 = rows * ch + 36; step = W / len(ks)
        for i, k in enumerate(ks):
            o += f'<g transform="translate({i*step + step/2 - 50:.1f} {y0}) scale({100/380:.4f})">{char(k, 100+i)}</g>'
        o += f'<text x="{W/2}" y="{H-18}" font-family="DejaVu Sans, Arial, sans-serif" font-size="21" text-anchor="middle" fill="{INK}">velikost emoji (100 px)</text>'
    return o + "</svg>"

open("sasek-grimasy.svg", "w", encoding="utf8").write(sheet(int(sys.argv[1]) if len(sys.argv) > 1 else 2))
