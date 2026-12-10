"""Gera as artes-mestre do logo Cockpit (direção B — Câmbio na Casa).

Uso: python docs/logo/gen_kit.py  (escreve em docs/logo/kit/master/)
"""
import math
import os

from gen import H, f, hex_flat, poly, svg, wordmark

OUT = os.path.join(os.path.dirname(__file__), "kit", "master")
os.makedirs(OUT, exist_ok=True)

NAVY = "#0F1F3A"   # Azul Box
GOLD = "#EAB308"   # Amarelo Marcha
WHITE = "#FFFFFF"


def gate(cx=128, cy=128, dx=50, hy=58, h=11, r=23, knob_dy=-4, fil=5, knob_shift=0):
    """Grelha de 6 marchas (duplo H) com a 6ª engatada (inferior direita), como furo."""
    x1, x2, x3 = cx - dx, cx, cx + dx
    yc = cy - 4 + knob_shift
    yT, yB = yc - hy, yc + hy
    yK = yB + knob_dy
    yk = yK - math.sqrt(r * r - h * h)
    a = lambda rr, large, sweep, x, y: f"A{f(rr)},{f(rr)} 0 {large} {sweep} {f(x)},{f(y)}"
    L = lambda x, y: f"L{f(x)},{f(y)}"
    if fil:
        c = lambda x, y, x2_, y2_: L(x, y) + " " + a(fil, 0, 0, x2_, y2_)
    else:
        c = lambda x, y, x2_, y2_: L(x, y)  # sem arredondamento: canto vivo
    F = fil
    d = [f"M{f(x1-h)},{f(yT)}", a(h, 0, 1, x1 + h, yT),
         c(x1 + h, yc - h - F, x1 + h + F, yc - h), c(x2 - h - F, yc - h, x2 - h, yc - h - F),
         L(x2 - h, yT), a(h, 0, 1, x2 + h, yT),
         c(x2 + h, yc - h - F, x2 + h + F, yc - h), c(x3 - h - F, yc - h, x3 - h, yc - h - F),
         L(x3 - h, yT), a(h, 0, 1, x3 + h, yT),
         L(x3 + h, yk), a(r, 1, 1, x3 - h, yk),
         c(x3 - h, yc + h + F, x3 - h - F, yc + h), c(x2 + h + F, yc + h, x2 + h, yc + h + F),
         L(x2 + h, yB), a(h, 0, 1, x2 - h, yB),
         c(x2 - h, yc + h + F, x2 - h - F, yc + h), c(x1 + h + F, yc + h, x1 + h, yc + h + F),
         L(x1 + h, yB), a(h, 0, 1, x1 - h, yB), "Z"]
    return " ".join(d), (x3, yK, r)


def symbol(color=NAVY, knob=GOLD, R=122, small=False, reversed_=False, ox=128, oy=128):
    if small:
        g, k = gate(ox, oy, dx=54, hy=50, h=17, r=29, knob_dy=-4, fil=0)
        R = 127
    elif reversed_:
        g, k = gate(ox, oy, h=12.5, r=24.5)
    else:
        g, k = gate(ox, oy)
    body = f'<path fill="{color}" fill-rule="evenodd" d="{poly(hex_flat(ox, oy, R))} {g}"/>'
    if knob:
        body += f'<circle fill="{knob}" cx="{f(k[0])}" cy="{f(k[1])}" r="{f(k[2] + 0.75)}"/>'
    return body


def wm(color, x, y, k):
    w, ww = wordmark()
    return f'<g fill="{color}" transform="translate({f(x)} {f(y)}) scale({k})">{w}</g>', ww * k


def save(name, w, h, body, title="Cockpit"):
    with open(os.path.join(OUT, name), "w", encoding="utf-8") as fh:
        fh.write(svg(w, h, body, title))


def horizontal(name, sym_color, knob, word_color, reversed_=False, bg=None):
    k = 1.05
    w_body, ww = wm(word_color, 256 + 56, 128 - H * k / 2, k)
    W = math.ceil(256 + 56 + ww + 8)
    pre = f'<rect width="{W}" height="256" fill="{bg}"/>' if bg else ""
    save(name, W, 256, pre + symbol(sym_color, knob, reversed_=reversed_) + w_body)


def stacked(name, sym_color, knob, word_color, reversed_=False, bg=None):
    k = 0.62
    _, ww = wordmark()
    W = math.ceil(max(256, ww * k) + 16)
    Hh = 256 + 36 + math.ceil(H * k) + 8
    sx = (W - 256) / 2
    sym = f'<g transform="translate({f(sx)} 0)">{symbol(sym_color, knob, reversed_=reversed_)}</g>'
    w_body, _ = wm(word_color, (W - ww * k) / 2, 256 + 36, k)
    pre = f'<rect width="{W}" height="{Hh}" fill="{bg}"/>' if bg else ""
    save(name, W, Hh, pre + sym + w_body)


def wordmark_only(name, color):
    k = 1.0
    _, ww = wordmark()
    W = math.ceil(ww * k + 16)
    body, _ = wm(color, 8, 8, k)
    save(name, W, 116, body)


if __name__ == "__main__":
    # Símbolo
    save("cockpit-symbol.svg", 256, 256, symbol())                               # cor: azul + amarelo
    save("cockpit-symbol-navy.svg", 256, 256, symbol(NAVY, None))                 # uma cor
    save("cockpit-symbol-reversed.svg", 256, 256, symbol(WHITE, GOLD, reversed_=True))  # sobre fundo escuro
    save("cockpit-symbol-small.svg", 256, 256, symbol(NAVY, GOLD, small=True))    # 16–48 px
    save("cockpit-symbol-small-reversed.svg", 256, 256, symbol(WHITE, GOLD, small=True))  # ícones em placa azul
    save("cockpit-symbol-small-mono.svg", 256, 256, symbol(NAVY, None, small=True))
    # Assinaturas
    horizontal("cockpit-horizontal.svg", NAVY, GOLD, NAVY)
    horizontal("cockpit-horizontal-reversed.svg", WHITE, GOLD, WHITE, reversed_=True)
    horizontal("cockpit-horizontal-on-navy.svg", WHITE, GOLD, WHITE, reversed_=True, bg=NAVY)
    stacked("cockpit-stacked.svg", NAVY, GOLD, NAVY)
    horizontal("cockpit-horizontal-mono.svg", NAVY, None, NAVY)
    stacked("cockpit-stacked-mono.svg", NAVY, None, NAVY)
    stacked("cockpit-stacked-reversed.svg", WHITE, GOLD, WHITE, reversed_=True)
    wordmark_only("cockpit-wordmark.svg", NAVY)
    print("ok", OUT)
