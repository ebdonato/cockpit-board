import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../shared/theme.css';
import { DocsShell } from './DocsShell';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <DocsShell badge="ECOSSISTEMA ABERTO" title="Contratos JSON Schema, Pistas e Interfaces">
      <p>
        Os contratos oficiais em JSON Schema Draft 2020-12 estão disponíveis offline neste servidor:
      </p>
      <ul className="font-mono-tabular list-disc pl-5 text-sky-300">
        <li>
          <a href="/schemas/v1/track.schema.json" className="hover:underline">
            /schemas/v1/track.schema.json
          </a>
        </li>
        <li>
          <a href="/schemas/v1/protocol.schema.json" className="hover:underline">
            /schemas/v1/protocol.schema.json
          </a>
        </li>
      </ul>
    </DocsShell>
  </StrictMode>,
);
