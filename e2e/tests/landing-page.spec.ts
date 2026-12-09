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

const DOWNLOADS_URL = 'https://github.com/ebdonato/cockpit-board/releases/download';

// Fronteira externa única interceptada nos testes: a API pública do GitHub Releases.
const RELEASES_API = /^https:\/\/api\.github\.com\/repos\/ebdonato\/cockpit-board\/releases(\?.*)?$/;
const API_ORIGIN = 'https://api.github.com';

// Nomes dos ativos como o release.yml publica: `cockpit-digital-v<versão>-<alvo>.<ext>` + `SHA256SUMS.txt`.
const ASSET_SUFFIXES = [
  'windows-x64.zip',
  'macos-arm64.zip',
  'macos-x64.zip',
  'linux-x64.tar.gz',
  'linux-arm64.tar.gz',
] as const;
type AssetSuffix = (typeof ASSET_SUFFIXES)[number];

const PACKAGE_LINKS: readonly { name: RegExp; suffix: AssetSuffix }[] = [
  { name: /Windows\s+x64\s+\.zip/, suffix: 'windows-x64.zip' },
  { name: /macOS\s+Apple Silicon \(ARM64\)\s+\.zip/, suffix: 'macos-arm64.zip' },
  { name: /macOS\s+Intel \(x64\)\s+\.zip/, suffix: 'macos-x64.zip' },
  { name: /Linux\s+x64\s+\.tar\.gz/, suffix: 'linux-x64.tar.gz' },
  { name: /Linux\s+ARM64\s+\.tar\.gz/, suffix: 'linux-arm64.tar.gz' },
];

interface ReleaseFixture {
  tag: string;
  publishedAt: string;
  prerelease?: boolean;
  draft?: boolean;
  /** Pacotes publicados na release; por padrão, os 5 alvos oficiais. */
  packages?: readonly AssetSuffix[];
}

/** Monta uma release no formato da API REST do GitHub (`GET /repos/{owner}/{repo}/releases`). */
function release({ tag, publishedAt, prerelease = false, draft = false, packages = ASSET_SUFFIXES }: ReleaseFixture) {
  const names = [...packages.map((suffix) => `cockpit-digital-${tag}-${suffix}`), 'SHA256SUMS.txt'];
  return {
    tag_name: tag,
    name: `Cockpit Digital ${tag}`,
    draft,
    prerelease,
    created_at: publishedAt,
    published_at: draft ? null : publishedAt,
    html_url: `https://github.com/ebdonato/cockpit-board/releases/tag/${tag}`,
    assets: names.map((name, index) => ({
      id: index + 1,
      name,
      state: 'uploaded',
      size: 8_000_000,
      browser_download_url: `${DOWNLOADS_URL}/${tag}/${name}`,
    })),
  };
}

type ApiResponse = { status: number; body: unknown } | 'network-failure';

/** Responde (ou derruba) as chamadas da página à API pública de Releases do GitHub. */
async function stubReleasesApi(page: Page, response: ApiResponse): Promise<void> {
  await page.route(RELEASES_API, (route) =>
    response === 'network-failure'
      ? route.abort('internetdisconnected')
      : route.fulfill({
          status: response.status,
          contentType: 'application/json; charset=utf-8',
          headers: { 'access-control-allow-origin': '*' },
          body: JSON.stringify(response.body),
        }),
  );
}

interface VisitorDevice {
  userAgent: string;
  platform: string;
  /** `navigator.userAgentData` (Client Hints); `null` simula navegadores sem a API (Firefox/Safari). */
  userAgentData: { platform: string; mobile: boolean; architecture: string; bitness: string } | null;
}

const MAC_APPLE_SILICON_CHROME: VisitorDevice = {
  // No Chrome, o user-agent do Mac diz "Intel" mesmo em Apple Silicon; só os Client Hints revelam `arm`.
  userAgent:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  platform: 'MacIntel',
  userAgentData: { platform: 'macOS', mobile: false, architecture: 'arm', bitness: '64' },
};

const WINDOWS_FIREFOX: VisitorDevice = {
  userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0',
  platform: 'Win32',
  userAgentData: null,
};

const LINUX_FIREFOX: VisitorDevice = {
  userAgent: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0',
  platform: 'Linux x86_64',
  userAgentData: null,
};

const LINUX_ARM_CHROME: VisitorDevice = {
  userAgent: 'Mozilla/5.0 (X11; Linux aarch64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  platform: 'Linux aarch64',
  userAgentData: { platform: 'Linux', mobile: false, architecture: 'arm', bitness: '64' },
};

/** Emula o navegador/SO do visitante (user-agent, plataforma e Client Hints) antes de qualquer script da página. */
async function emulateVisitor(page: Page, device: VisitorDevice): Promise<void> {
  await page.addInitScript((visitor: VisitorDevice) => {
    const define = (name: string, value: unknown) =>
      Object.defineProperty(Navigator.prototype, name, { configurable: true, get: () => value });
    define('userAgent', visitor.userAgent);
    define('platform', visitor.platform);
    const hints = visitor.userAgentData;
    define(
      'userAgentData',
      hints && {
        brands: [{ brand: 'Chromium', version: '131' }],
        mobile: hints.mobile,
        platform: hints.platform,
        getHighEntropyValues: async (keys: string[]) => ({
          brands: [{ brand: 'Chromium', version: '131' }],
          mobile: hints.mobile,
          platform: hints.platform,
          ...(keys.includes('architecture') ? { architecture: hints.architecture } : {}),
          ...(keys.includes('bitness') ? { bitness: hints.bitness } : {}),
        }),
      },
    );
  }, device);
}

/**
 * Coleta erros de console, exceções e respostas/requisições com falha durante o teste.
 * Falhas simuladas da API do GitHub ficam de fora: o próprio navegador as registra no console,
 * e o que se verifica nesses cenários é a degradação silenciosa da página.
 */
function watchPageHealth(page: Page): string[] {
  const problems: string[] = [];
  const fromGitHubApi = (url: string) => url.startsWith(API_ORIGIN);
  page.on('console', (message) => {
    if (message.type() === 'error' && !fromGitHubApi(message.location().url)) {
      problems.push(`console.error: ${message.text()}`);
    }
  });
  page.on('pageerror', (error) => problems.push(`pageerror: ${error.message}`));
  page.on('requestfailed', (request) => {
    if (!fromGitHubApi(request.url())) {
      problems.push(`requestfailed: ${request.url()}`);
    }
  });
  page.on('response', (response) => {
    if (response.status() >= 400 && !fromGitHubApi(response.url())) {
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
      // Sem release publicada por padrão; cada cenário de release registra a sua resposta por cima desta.
      await stubReleasesApi(page, { status: 200, body: [] });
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

    test('(a) prioriza a release estável mais recente, liga os 5 pacotes, SHA256SUMS.txt e notas e destaca o SO detectado', async ({
      page,
    }) => {
      await emulateVisitor(page, MAC_APPLE_SILICON_CHROME);
      await stubReleasesApi(page, {
        status: 200,
        body: [
          release({ tag: 'v1.4.0', publishedAt: '2026-11-30T15:00:00Z', draft: true }),
          // Candidato publicado sem a flag `prerelease` (como o release.yml faz hoje): o sufixo SemVer o denuncia.
          release({ tag: 'v1.3.0-rc.2', publishedAt: '2026-11-20T15:00:00Z' }),
          release({ tag: 'v1.3.0-rc.1', publishedAt: '2026-11-10T15:00:00Z', prerelease: true }),
          release({ tag: 'v1.2.0', publishedAt: '2026-10-05T15:00:00Z' }),
          release({ tag: 'v1.1.0', publishedAt: '2026-09-01T15:00:00Z' }),
        ],
      });
      await page.goto(site.baseUrl);

      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      await expect(download).toContainText('Versão mais recente: v1.2.0');
      await expect(download).toContainText('5 de outubro de 2026');
      await expect(download.getByText('pré-lançamento')).toHaveCount(0);

      const expected: Record<AssetSuffix, string> = {
        'windows-x64.zip': `${DOWNLOADS_URL}/v1.2.0/cockpit-digital-v1.2.0-windows-x64.zip`,
        'macos-arm64.zip': `${DOWNLOADS_URL}/v1.2.0/cockpit-digital-v1.2.0-macos-arm64.zip`,
        'macos-x64.zip': `${DOWNLOADS_URL}/v1.2.0/cockpit-digital-v1.2.0-macos-x64.zip`,
        'linux-x64.tar.gz': `${DOWNLOADS_URL}/v1.2.0/cockpit-digital-v1.2.0-linux-x64.tar.gz`,
        'linux-arm64.tar.gz': `${DOWNLOADS_URL}/v1.2.0/cockpit-digital-v1.2.0-linux-arm64.tar.gz`,
      };
      for (const target of PACKAGE_LINKS) {
        await expect(download.getByRole('link', { name: target.name })).toHaveAttribute('href', expected[target.suffix]);
      }
      await expect(download.getByRole('link', { name: 'SHA256SUMS.txt' })).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v1.2.0/SHA256SUMS.txt`,
      );
      await expect(download.getByRole('link', { name: 'Notas da release' })).toHaveAttribute(
        'href',
        'https://github.com/ebdonato/cockpit-board/releases/tag/v1.2.0',
      );
      await expect(download.getByRole('link', { name: 'Todas as versões no GitHub' })).toHaveAttribute('href', RELEASES_URL);

      // O SO detectado (macOS em Apple Silicon) é destacado na seção Baixar e no CTA principal do Hero.
      const recommended = download.getByRole('link', { name: /Recomendado para você/ });
      await expect(recommended).toHaveCount(1);
      await expect(recommended).toHaveAccessibleName(/macOS\s+Apple Silicon \(ARM64\)/);
      const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
      await expect(heroCta).toHaveAccessibleName(/Baixar para macOS/);
      await expect(heroCta).toContainText('v1.2.0');
      await expect(heroCta).toHaveAttribute('href', expected['macos-arm64.zip']);
    });

    test('(b) sem release estável, exibe o pré-lançamento mais recente com selo, tag e data e liga os pacotes diretos', async ({
      page,
    }) => {
      await emulateVisitor(page, LINUX_FIREFOX);
      await stubReleasesApi(page, {
        status: 200,
        body: [
          release({ tag: 'v0.2.0-rc.1', publishedAt: '2026-12-20T15:00:00Z', draft: true, prerelease: true }),
          release({ tag: 'v0.1.0-rc.2', publishedAt: '2026-12-09T15:00:00Z', prerelease: true }),
          release({ tag: 'v0.1.0-rc.1', publishedAt: '2026-12-01T15:00:00Z', prerelease: true }),
        ],
      });
      await page.goto(site.baseUrl);

      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      await expect(download).toContainText('Versão mais recente: v0.1.0-rc.2');
      await expect(download.getByText('pré-lançamento', { exact: true })).toBeVisible();
      await expect(download).toContainText('9 de dezembro de 2026');
      await expect(download.getByRole('link', { name: /Linux\s+x64\s+\.tar\.gz/ })).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v0.1.0-rc.2/cockpit-digital-v0.1.0-rc.2-linux-x64.tar.gz`,
      );
      await expect(download.getByRole('link', { name: /Windows\s+x64\s+\.zip/ })).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v0.1.0-rc.2/cockpit-digital-v0.1.0-rc.2-windows-x64.zip`,
      );
      await expect(download.getByRole('link', { name: 'SHA256SUMS.txt' })).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v0.1.0-rc.2/SHA256SUMS.txt`,
      );
      await expect(download.getByRole('link', { name: 'Notas da release' })).toHaveAttribute(
        'href',
        'https://github.com/ebdonato/cockpit-board/releases/tag/v0.1.0-rc.2',
      );

      // Sem Client Hints (Firefox), o SO vem do user-agent: Linux x86_64.
      await expect(download.getByRole('link', { name: /Recomendado para você/ })).toHaveAccessibleName(/Linux\s+x64/);
      const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
      await expect(heroCta).toHaveAccessibleName(/Baixar para Linux/);
      await expect(heroCta).toContainText('pré-lançamento');
      await expect(heroCta).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v0.1.0-rc.2/cockpit-digital-v0.1.0-rc.2-linux-x64.tar.gz`,
      );
    });

    test('(b) tag com sufixo SemVer de pré-lançamento recebe o selo mesmo publicada sem a flag `prerelease`', async ({
      page,
    }) => {
      await emulateVisitor(page, WINDOWS_FIREFOX);
      // É assim que o release.yml publica hoje o `v0.1.0-rc.1` (sem `--prerelease`).
      await stubReleasesApi(page, {
        status: 200,
        body: [release({ tag: 'v0.1.0-rc.1', publishedAt: '2026-12-09T06:17:09Z' })],
      });
      await page.goto(site.baseUrl);

      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      await expect(download).toContainText('Versão mais recente: v0.1.0-rc.1');
      await expect(download.getByText('pré-lançamento', { exact: true })).toBeVisible();
      await expect(download.getByRole('link', { name: /Recomendado para você/ })).toHaveAccessibleName(/Windows\s+x64/);
      const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
      await expect(heroCta).toHaveAccessibleName(/Baixar para Windows/);
      await expect(heroCta).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v0.1.0-rc.1/cockpit-digital-v0.1.0-rc.1-windows-x64.zip`,
      );
    });

    for (const [failure, response] of [
      ['falha de rede', 'network-failure'],
      ['rate limit (HTTP 403)', { status: 403, body: { message: 'API rate limit exceeded for 0.0.0.0.' } }],
      ['erro do servidor (HTTP 500)', { status: 500, body: { message: 'Server Error' } }],
      ['lista vazia', { status: 200, body: [] }],
      ['somente rascunhos', { status: 200, body: [release({ tag: 'v1.0.0', publishedAt: '2026-12-01T15:00:00Z', draft: true })] }],
      ['release sem os pacotes', { status: 200, body: [release({ tag: 'v1.0.0', publishedAt: '2026-12-01T15:00:00Z', packages: [] })] }],
    ] as const satisfies readonly (readonly [string, ApiResponse])[]) {
      test(`(c) ${failure} degrada silenciosamente para a página pública de Releases`, async ({ page }) => {
        await emulateVisitor(page, MAC_APPLE_SILICON_CHROME);
        await stubReleasesApi(page, response);
        const apiCalled = page.waitForRequest(RELEASES_API);
        await page.goto(site.baseUrl);
        await apiCalled;

        const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
        const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
        // O SO detectado continua destacado (sinal útil mesmo sem a API), mas todo link leva à página de Releases.
        await expect(download.getByRole('link', { name: /Recomendado para você/ })).toHaveAccessibleName(
          /macOS\s+Apple Silicon/,
        );
        await expect(heroCta).toHaveAttribute('href', RELEASES_URL);
        await expect(heroCta).toHaveAccessibleName(/Baixar o Cockpit Digital/);
        for (const target of PACKAGE_LINKS) {
          await expect(download.getByRole('link', { name: target.name })).toHaveAttribute('href', RELEASES_URL);
        }
        await expect(download.getByRole('link', { name: 'Notas da release' })).toHaveAttribute('href', RELEASES_URL);
        await expect(download.getByRole('link', { name: 'SHA256SUMS.txt' })).toHaveAttribute('href', RELEASES_URL);
        await expect(download.getByRole('link', { name: 'página de Releases no GitHub' })).toHaveAttribute(
          'href',
          RELEASES_URL,
        );
        await expect(download.getByText('pré-lançamento')).toHaveCount(0);
      });
    }

    test('(c) pacote do SO detectado ausente na release: só esse alvo e o CTA principal caem para a página de Releases', async ({
      page,
    }) => {
      await emulateVisitor(page, LINUX_ARM_CHROME);
      await stubReleasesApi(page, {
        status: 200,
        body: [
          release({
            tag: 'v1.0.0',
            publishedAt: '2026-12-01T15:00:00Z',
            packages: ['windows-x64.zip', 'macos-arm64.zip', 'macos-x64.zip', 'linux-x64.tar.gz'],
          }),
        ],
      });
      await page.goto(site.baseUrl);

      const download = page.getByRole('region', { name: 'Baixar o Cockpit Digital' });
      await expect(download).toContainText('Versão mais recente: v1.0.0');
      await expect(download.getByRole('link', { name: /Linux\s+x64\s+\.tar\.gz/ })).toHaveAttribute(
        'href',
        `${DOWNLOADS_URL}/v1.0.0/cockpit-digital-v1.0.0-linux-x64.tar.gz`,
      );
      const linuxArm = download.getByRole('link', { name: /Linux\s+ARM64\s+\.tar\.gz/ });
      await expect(linuxArm).toHaveAccessibleName(/Recomendado para você/);
      await expect(linuxArm).toHaveAttribute('href', RELEASES_URL);
      const heroCta = page.getByRole('region', { name: 'Cockpit Digital', exact: true }).getByRole('link', { name: /Baixar/ });
      await expect(heroCta).toHaveAttribute('href', RELEASES_URL);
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
