import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../shared/theme.css';
import { CreatePage } from './CreatePage';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <CreatePage />
  </StrictMode>,
);
