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
    'windows-x64': { os: 'Windows', arch: 'x64', file: '.zip' },
    'macos-arm64': { os: 'macOS', arch: 'Apple Silicon (ARM64)', file: '.zip' },
    'macos-x64': { os: 'macOS', arch: 'Intel (x64)', file: '.zip' },
    'linux-x64': { os: 'Linux', arch: 'x64', file: '.tar.gz' },
    'linux-arm64': { os: 'Linux', arch: 'ARM64', file: '.tar.gz' },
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
      for (const [target, { file }] of Object.entries(TARGETS)) {
        if (name.startsWith('cockpit-digital-') && name.endsWith(`-${target}${file}`)) {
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
        // Sem a arquitetura, vale a estimativa por sistema abaixo.
      }
      return targetFor(hints.platform.toLowerCase(), architecture.toLowerCase());
    }

    const userAgent = navigator.userAgent || '';
    if (/android|iphone|ipad|ipod|mobile/i.test(userAgent)) {
      return null;
    }
    const signals = `${userAgent} ${navigator.platform || ''}`.toLowerCase();
    const os = /windows|win32|win64/.test(signals)
      ? 'windows'
      : /mac/.test(signals)
        ? 'macos'
        : /linux|x11|cros/.test(signals)
          ? 'linux'
          : '';
    return targetFor(os, /aarch64|arm64|armv8/.test(signals) ? 'arm' : '');
  }

  function targetFor(os, architecture) {
    if (os.startsWith('windows')) {
      // Não há pacote ARM64 para Windows; o x64 roda via emulação no Windows on ARM.
      return 'windows-x64';
    }
    if (os.startsWith('mac')) {
      // O user-agent do Mac sempre diz "Intel"; sem Client Hints, presume Apple Silicon (todo Mac novo desde 2020).
      return architecture === 'x86' ? 'macos-x64' : 'macos-arm64';
    }
    if (os.startsWith('linux') || os.startsWith('chrome')) {
      return architecture === 'arm' ? 'linux-arm64' : 'linux-x64';
    }
    return null;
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

  function renderStatus(release, prerelease) {
    const status = document.querySelector('[data-release-status]');
    if (!status) {
      return;
    }
    const parts = ['Versão mais recente: ', element('strong', release.tag_name, 'release-tag')];
    if (prerelease) {
      parts.push(' ', element('span', 'pré-lançamento', 'release-badge'));
    }
    const date = formatDate(release.published_at);
    if (date) {
      const time = element('time', date);
      time.dateTime = release.published_at;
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

  function renderPrimary(target, url, release, prerelease) {
    const primary = document.querySelector('[data-download-primary]');
    const label = document.querySelector('[data-download-primary-label]');
    const detail = document.querySelector('[data-download-primary-detail]');
    if (!primary || !label || !detail) {
      return;
    }
    const { os, arch, file } = TARGETS[target];
    primary.href = url;
    label.textContent = `Baixar para ${os}`;
    detail.textContent = `${arch} · ${file} · ${release.tag_name}${prerelease ? ' (pré-lançamento)' : ''}`;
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
    const prerelease = isPrerelease(release);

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
    renderStatus(release, prerelease);
    if (target && downloads[target]) {
      renderPrimary(target, downloads[target], release, prerelease);
    }
  }

  main().catch(() => {
    // Degradação silenciosa: os links estáticos para a página de Releases permanecem.
  });
})();
