import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

// Strict 4-layer Pebble CSS architecture
import './styles/tokens.css';
import './styles/primitives.css';
import './styles/layout.css';
import './styles/features.css';

import { App } from './App';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>
);
