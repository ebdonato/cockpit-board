"""Gera os conceitos de logo do Cockpit Digital (SVG puro, sem <text>).

Uso: python docs/logo/gen.py  (escreve os SVGs em docs/logo/concepts/)
"""
import math
import os

OUT = os.path.join(os.path.dirname(__file__), "concepts")
os.makedirs(OUT, exist_ok=True)
S3 = math.sqrt(3)


def f(v):
    return f"{v:.2f}".rstrip("0").rstrip(".")


def poly(pts):
    return "M" + " L".join(f"{f(x)},{f(y)}" for x, y in pts) + " Z"


def inset(pts, t):
    """Offset de polígono convexo (sentido horário em coordenadas SVG) para dentro em t."""
    n = len(pts)
    lines = []
    for i in range(n):
        (x1, y1), (x2, y2) = pts[i], pts[(i + 1) % n]
        dx, dy = x2 - x1, y2 - y1
        L = math.hypot(dx, dy)
        nx, ny = -dy / L, dx / L  # normal para dentro (horário, y para baixo)
        lines.append(((x1 + nx * t, y1 + ny * t), (dx, dy)))
    out = []
    for i in range(n):
        (p, d), (q, e) = lines[i - 1], lines[i]
        den = d[0] * e[1] - d[1] * e[0]
        s = ((q[0] - p[0]) * e[1] - (q[1] - p[1]) * e[0]) / den
        out.append((p[0] + d[0] * s, p[1] + d[1] * s))
    return out


def move(pts, dx, dy, k=1.0):
    return [(x * k + dx, y * k + dy) for x, y in pts]


def hex_pointy(cx, cy, r):
    return [(cx + r * math.cos(math.radians(a)), cy + r * math.sin(math.radians(a))) for a in (-90, -30, 30, 90, 150, 210)]


def hex_flat(cx, cy, r):
    return [(cx + r * math.cos(math.radians(a)), cy + r * math.sin(math.radians(a))) for a in (-120, -60, 0, 60, 120, 180)]


def svg(w, h, body, title):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {f(w)} {f(h)}" width="{f(w)}" height="{f(h)}">'
            f"<title>{title}</title>{body}</svg>\n")


def save(name, content):
    with open(os.path.join(OUT, name), "w", encoding="utf-8") as fh:
        fh.write(content)


# ---------------------------------------------------------------- wordmark
# Letras "corte hexagonal": altura 100, haste T, pontas laterais a 60°.
H, T = 100, 24
A60 = (H / 2) / math.tan(math.radians(60))  # profundidade da ponta a 60°


def hexring(W):
    outer = [(A60, 0), (W - A60, 0), (W, H / 2), (W - A60, H), (A60, H), (0, H / 2)]
    return outer, inset(outer, T)


def glyph_C(W=112):
    o, i = hexring(W)
    px = W - A60 + A60 * T / (H / 2)
    pts = [o[1], (px, T), i[1], i[0], i[5], i[4], i[3], (px, H - T), o[3], o[4], o[5], o[0]]
    return [poly(pts)], W


def glyph_O(W=112, core=False):
    o, i = hexring(W)
    paths = [poly(o) + " " + poly(i[::-1])]
    if core:
        c = inset(i, 9)
        paths.append(poly(c))
    return paths, W


def glyph_K():
    hw = T / math.sin(math.radians(60))
    x0 = T - 10
    Wk = x0 + A60 + hw
    stem = poly([(0, 0), (T, 0), (T, H), (0, H)])
    chev = poly([(x0, H / 2), (x0 + A60, 0), (Wk, 0), (x0 + hw, H / 2), (Wk, H), (x0 + A60, H)])
    return [stem, chev], Wk


def glyph_P(Wp=80, bh=64):
    a = (bh / 2) / math.tan(math.radians(60))
    outer = [(0, 0), (Wp - a, 0), (Wp, bh / 2), (Wp - a, bh), (0, bh)]
    inner = inset(outer, T)
    inner[0] = (T, inner[0][1])
    inner[-1] = (T, inner[-1][1])
    stem = poly([(0, 0), (T, 0), (T, H), (0, H)])
    return [stem, poly(outer) + " " + poly(inner[::-1])], Wp


def glyph_I():
    return [poly([(0, 0), (T, 0), (T, H), (0, H)])], T


def glyph_T(Wt=78):
    m = (Wt - T) / 2
    return [poly([(0, 0), (Wt, 0), (Wt, T), (m + T, T), (m + T, H), (m, H), (m, T), (0, T)])], Wt


def wordmark(core=False):
    parts = [glyph_C(), glyph_O(core=core), glyph_C(), glyph_K(), glyph_P(), glyph_I(), glyph_T()]
    gaps = [3, 9, 5, 12, 14, 12, 0]  # espaçamento óptico: pontas hexagonais pedem menos ar
    x, body = 0, []
    for (paths, w), gap in zip(parts, gaps):
        for p in paths:
            body.append(f'<path transform="translate({f(x)} 0)" d="{p}"/>')
        x += w + gap
    return "".join(body), x


# ---------------------------------------------------------------- A: Curva de Casas
def concept_a():
    R, gap = 42, 9
    d = S3 * R + gap
    cells = []
    for ang in (60, 120, 180, 240, 300):
        cx = d * math.cos(math.radians(ang))
        cy = d * math.sin(math.radians(ang))
        cells.append(hex_pointy(cx, cy, R))
    xs = [x for c in cells for x, _ in c]
    ys = [y for c in cells for _, y in c]
    dx = 128 - (min(xs) + max(xs)) / 2
    dy = 128 - (min(ys) + max(ys)) / 2
    body = "".join(f'<path d="{poly(move(c, dx, dy))}"/>' for c in cells)
    return body


# ---------------------------------------------------------------- B: Câmbio na Casa
def concept_b():
    hexo = hex_flat(128, 128, 122)
    h, r = 11, 23
    x1, x2, x3 = 78, 128, 178
    yT, yB, yc = 70, 186, 128
    yK = yB - 4  # 6ª marcha engatada (inferior direita)
    yk = yK - math.sqrt(r * r - h * h)
    gate = (f"M{x1-h},{yT} A{h},{h} 0 0 1 {x1+h},{yT} L{x1+h},{yc-h} L{x2-h},{yc-h} L{x2-h},{yT} "
            f"A{h},{h} 0 0 1 {x2+h},{yT} L{x2+h},{yc-h} L{x3-h},{yc-h} L{x3-h},{yT} "
            f"A{h},{h} 0 0 1 {x3+h},{yT} L{x3+h},{f(yk)} A{r},{r} 0 1 1 {x3-h},{f(yk)} "
            f"L{x3-h},{yc+h} L{x2+h},{yc+h} L{x2+h},{yB} A{h},{h} 0 0 1 {x2-h},{yB} L{x2-h},{yc+h} "
            f"L{x1+h},{yc+h} L{x1+h},{yB} A{h},{h} 0 0 1 {x1-h},{yB} Z")
    return f'<path fill-rule="evenodd" d="{poly(hexo)} {gate}"/>'


# ---------------------------------------------------------------- C: C de Casa
def concept_c():
    paths, W = glyph_C(W=112)
    _, inner = hexring(112)
    core = inset(inner, 11)
    k = 1.95
    w, hh = W * k, H * k
    dx, dy = (256 - w) / 2 + 14, (256 - hh) / 2
    body = "".join(f'<path transform="translate({f(dx)} {f(dy)}) scale({k})" d="{p}"/>' for p in paths)
    body += f'<path transform="translate({f(dx)} {f(dy)}) scale({k})" d="{poly(core)}"/>'
    return body


def lockup(symbol_body, core=False, name="", title=""):
    wm, ww = wordmark(core=core)
    k = 1.05
    gap = 56
    x0 = 256 + gap
    y0 = 128 - H * k / 2
    W = x0 + ww * k + 8
    body = f"<g>{symbol_body}</g>" if symbol_body else ""
    if not symbol_body:
        x0, W = 8, ww * k + 16
    body += f'<g transform="translate({f(x0)} {f(y0)}) scale({k})">{wm}</g>'
    save(name, svg(W, 256, body, title))


if __name__ == "__main__":
    a, b, c = concept_a(), concept_b(), concept_c()
    save("a-symbol.svg", svg(256, 256, a, "Cockpit — Curva de Casas"))
    save("b-symbol.svg", svg(256, 256, b, "Cockpit — Câmbio na Casa"))
    save("c-symbol.svg", svg(256, 256, c, "Cockpit — C de Casa"))
    lockup(a, name="a-lockup.svg", title="Cockpit — Curva de Casas")
    lockup(b, name="b-lockup.svg", title="Cockpit — Câmbio na Casa")
    lockup(None, core=True, name="c-lockup.svg", title="Cockpit — C de Casa")
    print("ok", OUT)
