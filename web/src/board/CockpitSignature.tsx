import kitSvg from './assets/cockpit-horizontal-reversed.svg?raw';

// Assinatura horizontal invertida do kit (docs/logo/kit/master). O letreiro é desenhado à mão:
// a arte é embutida tal como está, nunca recriada com fonte.
export const SIGNATURE_VIEWBOX_WIDTH = 996;
export const SIGNATURE_VIEWBOX_HEIGHT = 256;
/** Diâmetro da bola da alavanca em unidades do viewBox (r = 25,25). */
export const SIGNATURE_BALL_DIAMETER = 50.5;

/** Largura de exibição no lobby (o guia exige no mínimo 120 px). */
export const SIGNATURE_WIDTH_PX = 160;
export const SIGNATURE_HEIGHT_PX =
  Math.round(((SIGNATURE_WIDTH_PX * SIGNATURE_VIEWBOX_HEIGHT) / SIGNATURE_VIEWBOX_WIDTH) * 100) / 100;
/** Área de proteção: 1 × o diâmetro da bola, em todos os lados. */
const CLEAR_SPACE_PX = Math.ceil((SIGNATURE_BALL_DIAMETER * SIGNATURE_WIDTH_PX) / SIGNATURE_VIEWBOX_WIDTH);

/**
 * Troca width/height da tag <svg> raiz pelo tamanho de exibição (o viewBox fica intacto) e a
 * esconde da árvore de acessibilidade. Lança erro se não houver tag <svg> para ajustar.
 */
export function sizeSignatureSvg(svg: string, widthPx: number, heightPx: number): string {
  const root = /<svg\b([^>]*)>/.exec(svg);
  if (!root) {
    throw new Error('CockpitSignature: a arte do kit não tem tag <svg> para dimensionar');
  }
  const attrs = root[1].replace(/\s(?:width|height)\s*=\s*(?:"[^"]*"|'[^']*')/g, '').trimEnd();
  const tag = `<svg${attrs} width="${widthPx}" height="${heightPx}" aria-hidden="true" focusable="false">`;
  return svg.slice(0, root.index) + tag + svg.slice(root.index + root[0].length);
}

const markup = sizeSignatureSvg(kitSvg.trim(), SIGNATURE_WIDTH_PX, SIGNATURE_HEIGHT_PX);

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
