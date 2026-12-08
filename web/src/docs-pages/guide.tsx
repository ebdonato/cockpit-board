import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../shared/theme.css';
import { DocsShell } from './DocsShell';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <DocsShell badge="GUIA DA SALA" title="Como conectar na rede local">
      <p>
        Conecte o computador do <strong>Anfitrião</strong> e os celulares dos{' '}
        <strong>Pilotos</strong> na mesma rede Wi-Fi. Escaneie o QR code exibido no{' '}
        <strong>Tabuleiro</strong> para abrir o <strong>Painel de Controle</strong> sem instalar
        aplicativos.
      </p>
      <p>
        Caso a tela do celular bloqueie ou a aba feche, basta reabrir a página para reconectar
        automaticamente ao mesmo carro.
      </p>
    </DocsShell>
  </StrictMode>,
);
