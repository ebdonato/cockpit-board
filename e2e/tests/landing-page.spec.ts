import { expect, test, type Page } from '@playwright/test';
import { startStaticSite, type RunningStaticSite } from './static-site';

const PAGES_URL = 'https://ebdonato.github.io/cockpit-board/';
const RELEASES_URL = 'https://github.com/ebdonato/cockpit-board/releases';
const HERO_CAPTURE ='img/capturas/01-tabuleiro-corrida-interlagos.png';

// As 5 capturas reais geradas por `bun run screenshots` (#27), na ordem da Galeria de Telas.
const CAPTURES = [
  { file: '01-tabuleiro-corrida-interlagos.png', width: 1280, caption: 'Tabuleiro em corrida' },
  { file: '02-painel-de-controle-turno-ativo.png', width: 390, caption: 'Painel de Controle' },
  { file: '03-tabuleiro-lobby-qr-code.png', width: 1280, caption: 'QR Code' },
  { file: '04-painel-de-controle-pit-stop-boxes.png', width: 390, caption: 'Pit-Stop' },
  { file: '05-anfitriao-controle-da-corrida.png', width: 1280, caption: 'Anfitrião' },
] as const;

/** Coleta erros de console, exceções e respostas/requisições com falha durante o teste. */
function watchPageHealth(page: Page): string[] {
  const problems: string[] = [];
  page.on('console', (message) => {
    if (message.type() === 'error') {
      problems.push(`console.error: ${message.text()}`);
    }
  });
  page.on('pageerror', (error) => problems.push(`pageerror: ${error.message}`));
  page.on('requestfailed', (request) => problems.push(`requestfailed: ${request.url()}`));
  page.on('response', (response) => {
    if (response.status() >= 400) {
      problems.push(`HTTP ${response.status()}: ${response.url()}`);
    }
  });
  return problems;
}

for (const basePath of ['/', '/cockpit-board/'] as const) {
  test.describe(`Landing page servida em ${basePath}`, () => {
    let site: RunningStaticSite;
    let problems: string[];

    test.beforeAll(async () => {
      site = await startStaticSite(basePath);
    });

    test.afterAll(async () => {
      await site.close();
    });

    test.beforeEach(async ({ page, context }) => {
      // O site é zero-build e 100% local: qualquer recurso externo é bloqueado (e acusado pelo watcher).
      await context.route(
        (url) => !url.href.startsWith(new URL(site.baseUrl).origin),
        (route) => route.abort('blockedbyclient'),
      );
      problems = watchPageHealth(page);
    });

    test.afterEach(() => {
      expect(problems, 'a página não deve registrar erros de console, exceções nem recursos quebrados').toEqual([]);
    });

    test('carrega em PT-BR com favicon oficial e metadados Open Graph / Twitter Card', async ({ page, request }) => {
      await page.goto(site.baseUrl);

      await expect(page.locator('html')).toHaveAttribute('lang', 'pt-BR');
      await expect(page).toHaveTitle(/Cockpit Digital/);
      await expect(page.getByRole('heading', { level: 1 })).toContainText('Cockpit Digital');

      const faviconHref = await page.locator('link[rel="icon"][type="image/svg+xml"]').getAttribute('href');
      expect(faviconHref, 'favicon precisa de caminho relativo').toMatch(/^(?!\/|https?:)/);
      const favicon = await request.get(new URL(faviconHref ?? '', page.url()).href);
      expect(favicon.ok()).toBe(true);
      expect(favicon.headers()['content-type']).toContain('image/svg+xml');
      expect(await favicon.text()).toContain('<svg');

      const meta = (selector: string) => page.locator(`meta[${selector}]`).getAttribute('content');
      expect(await meta('property="og:title"')).toContain('Cockpit Digital');
      expect(await meta('property="og:description"')).toBeTruthy();
      expect(await meta('property="og:url"')).toBe(PAGES_URL);
      expect(await meta('property="og:image"')).toBe(`${PAGES_URL}${HERO_CAPTURE}`);
      expect(await meta('name="twitter:card"')).toBe('summary_large_image');
      expect(await meta('name="twitter:image"')).toBe(`${PAGES_URL}${HERO_CAPTURE}`);

      const ogImage = await request.get(new URL(HERO_CAPTURE, site.baseUrl).href);
      expect(ogImage.ok()).toBe(true);
      expect(ogImage.headers()['content-type']).toBe('image/png');
    });

    test('barra de navegação fixa leva às seções principais e aponta para Regras e GitHub', async ({ page }) => {
      await page.goto(site.baseUrl);
      const nav = page.getByRole('navigation', { name: 'Principal' });

      for (const [label, heading] of [
        ['Como funciona', 'Como funciona'],
        ['Telas', 'Galeria de Telas'],
        ['Recursos', 'Recursos do Modo Fórmula 1'],
        ['Baixar', 'Baixar o Cockpit Digital'],
      ] as const) {
        await nav.getByRole('link', { name: label, exact: true }).click();
        await expect(page.getByRole('heading', { level: 2, name: heading })).toBeInViewport();
        await expect(nav).toBeInViewport();
      }

      await expect(nav.getByRole('link', { name: 'Regras', exact: true })).toHaveAttribute('href', 'regras.html');
      await expect(nav.getByRole('link', { name: 'GitHub', exact: true })).toHaveAttribute(
        'href',
        'https://github.com/ebdonato/cockpit-board',
      );
    });

    test('Galeria de Telas exibe as 5 capturas reais decodificadas e legendadas', async ({ page }) => {
      await page.goto(site.baseUrl);
      const gallery = page.locator('#telas');
      const shots = gallery.getByRole('figure');
      await expect(shots).toHaveCount(5);

      for (const [index, capture] of CAPTURES.entries()) {
        const shot = shots.nth(index);
        const image = shot.getByRole('img');
        await image.scrollIntoViewIfNeeded();
        await expect(image).toHaveAttribute('src', `img/capturas/${capture.file}`);
        await expect.poll(() => image.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBe(
          capture.width,
        );
        await expect(shot).toContainText(capture.caption);
      }
    });

    test('lightbox amplia a captura com legenda e fecha pelo botão, pelo fundo e por Escape', async ({ page }) => {
      await page.goto(site.baseUrl);
      const gallery = page.locator('#telas');
      const lightbox = page.getByRole('dialog');

      const openShot = async (index: number) => {
        await gallery.getByRole('figure').nth(index).getByRole('link').click();
        await expect(lightbox).toBeVisible();
        const enlarged = lightbox.getByRole('img');
        await expect(enlarged).toHaveAttribute('src', new RegExp(`img/capturas/${CAPTURES[index].file}$`));
        await expect.poll(() => enlarged.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBe(
          CAPTURES[index].width,
        );
        await expect(lightbox).toContainText(CAPTURES[index].caption);
      };

      await openShot(0);
      await lightbox.getByRole('button', { name: 'Fechar ampliação' }).click();
      await expect(lightbox).toBeHidden();

      await openShot(1);
      await page.mouse.click(8, page.viewportSize()!.height - 8);
      await expect(lightbox).toBeHidden();

      await openShot(4);
      await page.keyboard.press('Escape');
      await expect(lightbox).toBeHidden();

      // A página continua na Galeria (o link da captura não navegou para o PNG).
      expect(page.url()).toBe(site.baseUrl);
    });

    test('seção Baixar oferece os 5 pacotes com fallback para a página pública de Releases', async ({ page }) => {
      await page.goto(site.baseUrl);

      const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
      await expect(heroCta).toHaveAttribute('href', RELEASES_URL);

      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      for (const target of [
        /Windows\s+x64\s+\.zip/,
        /macOS\s+Apple Silicon \(ARM64\)\s+\.zip/,
        /macOS\s+Intel \(x64\)\s+\.zip/,
        /Linux\s+x64\s+\.tar\.gz/,
        /Linux\s+ARM64\s+\.tar\.gz/,
      ]) {
        await expect(download.getByRole('link', { name: target })).toHaveAttribute('href', RELEASES_URL);
      }
      await expect(download.getByRole('link', { name: 'Notas da release' })).toHaveAttribute('href', RELEASES_URL);
      await expect(download.getByRole('link', { name: 'SHA256SUMS.txt' })).toHaveAttribute('href', RELEASES_URL);
    });

    test('bloco "Primeiro uso — binários sem assinatura" expande com orientações para Windows, macOS e Linux', async ({
      page,
    }) => {
      await page.goto(site.baseUrl);
      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      const toggle = download.getByText('Primeiro uso — binários sem assinatura');

      await expect(download.getByText('Executar assim mesmo')).toBeHidden();
      await toggle.click();

      await expect(download.getByRole('heading', { name: /Windows · SmartScreen/ })).toBeVisible();
      await expect(download.getByText('Executar assim mesmo')).toBeVisible();
      await expect(download.getByRole('heading', { name: /macOS · Gatekeeper/ })).toBeVisible();
      await expect(download.getByText('xattr -d com.apple.quarantine ./cockpit')).toBeVisible();
      await expect(download.getByRole('heading', { name: /Linux/ })).toBeVisible();
      await expect(download.getByText('chmod +x ./cockpit && ./cockpit')).toBeVisible();
    });

    test('rodapé liga ao manual, ao repositório e às issues e declara o projeto de fã sem afiliação com a Grow', async ({
      page,
    }) => {
      await page.goto(site.baseUrl);
      const footer = page.getByRole('contentinfo');

      await expect(footer.getByRole('link', { name: /Regras do jogo/ })).toHaveAttribute('href', 'regras.html');
      await expect(footer.getByRole('link', { name: /Repositório/ })).toHaveAttribute(
        'href',
        'https://github.com/ebdonato/cockpit-board',
      );
      await expect(footer.getByRole('link', { name: /issues/ })).toHaveAttribute(
        'href',
        'https://github.com/ebdonato/cockpit-board/issues',
      );
      await expect(footer).toContainText('Projeto independente de fã');
      await expect(footer).toContainText('sem qualquer afiliação comercial com a Grow');
    });

    test('navega até o manual de regras com as figuras escaneadas e volta para a landing page', async ({ page }) => {
      await page.goto(site.baseUrl);
      await page.getByRole('navigation', { name: 'Principal' }).getByRole('link', { name: 'Regras', exact: true }).click();

      await expect(page).toHaveURL(`${site.baseUrl}regras.html`);
      await expect(page.getByRole('heading', { level: 2, name: 'Fórmula 1' })).toBeVisible();
      await page.waitForLoadState('load');
      const scans = page.locator('main figure img');
      expect(await scans.count()).toBeGreaterThanOrEqual(37);
      const undecoded = await scans.evaluateAll((images) =>
        (images as HTMLImageElement[]).filter((img) => !img.complete || img.naturalWidth === 0).map((img) => img.src),
      );
      expect(undecoded, 'todas as figuras escaneadas do manual devem carregar').toEqual([]);

      await page.getByRole('link', { name: '← Voltar para o Cockpit Digital' }).click();
      await expect(page).toHaveURL(site.baseUrl);
      await expect(page.getByRole('heading', { level: 1 })).toContainText('Cockpit Digital');
    });
  });
}
