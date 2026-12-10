import kitSvg from './assets/cockpit-horizontal-reversed.svg?raw';

// Assinatura horizontal invertida do kit (docs/logo/kit/master). O letreiro é desenhado à mão:
// a arte é embutida tal como está, nunca recriada com fonte.
const VIEWBOX_WIDTH = 996;
const VIEWBOX_HEIGHT = 256;
// Diâmetro da bola da alavanca em unidades do viewBox (r = 25,25).
const BALL_DIAMETER = 50.5;

/** Largura de exibição no lobby (o guia exige no mínimo 120 px). */
const WIDTH_PX = 160;
const HEIGHT_PX = Math.round(((WIDTH_PX * VIEWBOX_HEIGHT) / VIEWBOX_WIDTH) * 100) / 100;
/** Área de proteção: 1 × o diâmetro da bola, em todos os lados. */
const CLEAR_SPACE_PX = Math.ceil((BALL_DIAMETER * WIDTH_PX) / VIEWBOX_WIDTH);

const markup = kitSvg
  .trim()
  .replace(
    `width="${VIEWBOX_WIDTH}" height="${VIEWBOX_HEIGHT}"`,
    `width="${WIDTH_PX}" height="${HEIGHT_PX}" aria-hidden="true" focusable="false"`,
  );

export function CockpitSignature() {
  return (
    <div
      role="img"
      aria-label="Cockpit"
      className="inline-block shrink-0 leading-none [&>svg]:block"
      style={{ padding: `${CLEAR_SPACE_PX}px` }}
      dangerouslySetInnerHTML={{ __html: markup }}
    />
  );
}
