import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './styles/tokens.css';
import './styles/base.css';
import './styles/motion.css';
import './styles/shell.css';
import './styles/views.css';
import './styles/player.css';
import { App } from './App';
import { KinoStoreProvider } from './core/store';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <KinoStoreProvider>
      <App />
    </KinoStoreProvider>
  </StrictMode>,
);
