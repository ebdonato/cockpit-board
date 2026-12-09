// Download via GitHub Releases (vanilla JS, sem build).
// Sem JavaScript — ou se a API pública do GitHub falhar, atingir o limite de requisições, não tiver
// release ou faltar algum pacote — cada link continua apontando para a página pública de Releases.
(() => {
  'use strict';

  const REPO_URL = 'https://github.com/ebdonato/cockpit-board';
  const RELEASES_PAGE = `${REPO_URL}/releases`;
  const API_URL = 'https://api.github.com/repos/ebdonato/cockpit-board/releases?per_page=30';
  const API_TIMEOUT_MS = 8000;

  // Os 5 pacotes oficiais (ver .github/workflows/release.yml): `cockpit-digital-v<versão>-<alvo>.<ext>`.
  const TARGETS = {
    'windows-x64': { os: 'Windows', arch: 'x64', extension: '.zip' },
    'macos-arm64': { os: 'macOS', arch: 'Apple Silicon (ARM64)', extension: '.zip' },
    'macos-x64': { os: 'macOS', arch: 'Intel (x64)', extension: '.zip' },
    'linux-x64': { os: 'Linux', arch: 'x64', extension: '.tar.gz' },
    'linux-arm64': { os: 'Linux', arch: 'ARM64', extension: '.tar.gz' },
  };
  const CHECKSUMS_ASSET = 'SHA256SUMS.txt';

  // Tag SemVer com sufixo de pré-lançamento (ex.: `v0.1.0-rc.1`, `v2.0.0-beta`).
  const PRERELEASE_TAG = /^v?\d+\.\d+\.\d+-[0-9A-Za-z.-]+/;

  const isPrerelease = (release) => release.prerelease === true || PRERELEASE_TAG.test(release.tag_name);

  /** Release estável mais recente; sem nenhuma estável, o pré-lançamento publicado mais recente. */
  function selectRelease(releases) {
    const published = releases.filter(
      (release) => release && release.draft !== true && typeof release.tag_name === 'string' && Array.isArray(release.assets),
    );
    return published.find((release) => !isPrerelease(release)) ?? published.find(isPrerelease) ?? null;
  }

  const isRepoUrl = (url, prefix) => typeof url === 'string' && url.startsWith(`${RELEASES_PAGE}/${prefix}`);

  /** Mapeia os ativos da release para os alvos oficiais (por sufixo, sem depender da versão). */
  function mapAssets(release) {
    const downloads = {};
    for (const asset of release.assets) {
      const name = asset && asset.name;
      const url = asset && asset.browser_download_url;
      if (typeof name !== 'string' || !isRepoUrl(url, 'download/')) {
        continue;
      }
      if (name === CHECKSUMS_ASSET) {
        downloads.checksums = url;
        continue;
      }
      for (const [target, { extension }] of Object.entries(TARGETS)) {
        if (name.startsWith('cockpit-digital-') && name.endsWith(`-${target}${extension}`)) {
          downloads[target] = url;
        }
      }
    }
    return downloads;
  }

  async function fetchReleases() {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), API_TIMEOUT_MS);
    try {
      const response = await fetch(API_URL, {
        headers: { Accept: 'application/vnd.github+json' },
        signal: controller.signal,
      });
      if (!response.ok) {
        return [];
      }
      const body = await response.json();
      return Array.isArray(body) ? body : [];
    } finally {
      clearTimeout(timer);
    }
  }

  // Família de SO reconhecida na plataforma dos Client Hints (`Windows`, `macOS`, `Linux`, `Chrome OS`)
  // ou no user-agent/`navigator.platform`.
  const OS_PATTERNS = [
    ['windows', /windows|win32|win64/],
    ['macos', /mac/],
    ['linux', /linux|x11|cros|chrome os/],
  ];

  // Pacote de cada SO conforme a arquitetura detectada (`arm`, `x86` ou desconhecida → `default`).
  const TARGET_BY_OS = {
    // Não há pacote ARM64 para Windows; o x64 roda via emulação no Windows on ARM.
    windows: { default: 'windows-x64' },
    // O user-agent do Mac sempre diz "Intel"; sem Client Hints, presume Apple Silicon (todo Mac novo desde 2020).
    macos: { x86: 'macos-x64', default: 'macos-arm64' },
    linux: { arm: 'linux-arm64', default: 'linux-x64' },
  };

  function targetFor(platform, architecture) {
    const match = OS_PATTERNS.find(([, pattern]) => pattern.test(platform));
    if (!match) {
      return null;
    }
    const byArchitecture = TARGET_BY_OS[match[0]];
    return byArchitecture[architecture] ?? byArchitecture.default;
  }

  /** Alvo mais provável do visitante: Client Hints quando disponíveis, senão user-agent/plataforma. */
  async function detectTarget() {
    const hints = navigator.userAgentData;
    if (hints && typeof hints.platform === 'string' && hints.platform !== '') {
      if (hints.mobile) {
        return null;
      }
      let architecture = '';
      try {
        ({ architecture = '' } = await hints.getHighEntropyValues(['architecture', 'bitness']));
      } catch {
        // Sem a arquitetura, vale o pacote padrão do SO detectado.
      }
      return targetFor(hints.platform.toLowerCase(), architecture.toLowerCase());
    }

    const userAgent = navigator.userAgent || '';
    if (/android|iphone|ipad|ipod|mobile/i.test(userAgent)) {
      return null;
    }
    const signals = `${userAgent} ${navigator.platform || ''}`.toLowerCase();
    return targetFor(signals, /aarch64|arm64|armv8/.test(signals) ? 'arm' : '');
  }

  function formatDate(isoDate) {
    const date = new Date(isoDate);
    if (Number.isNaN(date.getTime())) {
      return null;
    }
    return date.toLocaleDateString('pt-BR', { day: 'numeric', month: 'long', year: 'numeric' });
  }

  function element(tag, text, className) {
    const node = document.createElement(tag);
    node.textContent = text;
    if (className) {
      node.className = className;
    }
    return node;
  }

  /** Versão exibida na página: tag, data de publicação e se é pré-lançamento. */
  function describeVersion(release) {
    return { tag: release.tag_name, publishedAt: release.published_at, prerelease: isPrerelease(release) };
  }

  function renderStatus(version) {
    const status = document.querySelector('[data-release-status]');
    if (!status) {
      return;
    }
    const parts = ['Versão mais recente: ', element('strong', version.tag, 'release-tag')];
    if (version.prerelease) {
      parts.push(' ', element('span', 'pré-lançamento', 'release-badge'));
    }
    const date = formatDate(version.publishedAt);
    if (date) {
      const time = element('time', date);
      time.dateTime = version.publishedAt;
      parts.push(' · publicada em ', time);
    }
    status.replaceChildren(...parts);
  }

  function highlight(target) {
    const card = document.querySelector(`[data-download-target="${target}"]`);
    if (!card || card.hasAttribute('data-detected')) {
      return;
    }
    card.setAttribute('data-detected', '');
    card.prepend(element('span', 'Recomendado para você', 'platform__detected'));
  }

  function renderPrimary(target, url, version) {
    const primary = document.querySelector('[data-download-primary]');
    const label = document.querySelector('[data-download-primary-label]');
    const detail = document.querySelector('[data-download-primary-detail]');
    if (!primary || !label || !detail) {
      return;
    }
    const { os, arch, extension } = TARGETS[target];
    primary.href = url;
    label.textContent = `Baixar para ${os}`;
    detail.textContent = `${arch} · ${extension} · ${version.tag}${version.prerelease ? ' (pré-lançamento)' : ''}`;
  }

  async function main() {
    const [target, releases] = await Promise.all([detectTarget().catch(() => null), fetchReleases().catch(() => [])]);
    if (target) {
      highlight(target);
    }

    const release = selectRelease(releases);
    const downloads = release ? mapAssets(release) : {};
    if (!release || !Object.keys(TARGETS).some((key) => downloads[key])) {
      return;
    }

    for (const link of document.querySelectorAll('[data-download-target]')) {
      const url = downloads[link.getAttribute('data-download-target')];
      if (url) {
        link.href = url;
      }
    }
    const checksums = document.querySelector('[data-release-checksums]');
    if (checksums && downloads.checksums) {
      checksums.href = downloads.checksums;
    }
    const notes = document.querySelector('[data-release-notes]');
    if (notes && isRepoUrl(release.html_url, 'tag/')) {
      notes.href = release.html_url;
    }
    const version = describeVersion(release);
    renderStatus(version);
    if (target && downloads[target]) {
      renderPrimary(target, downloads[target], version);
    }
  }

  main().catch(() => {
    // Degradação silenciosa: os links estáticos para a página de Releases permanecem.
  });
})();
