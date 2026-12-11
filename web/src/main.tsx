import { createRoot } from 'react-dom/client';
import { App } from './App.tsx';
import { browserStore } from './lib/store.ts';
import { WebVault } from './lib/vault.ts';
import './styles.css';

const vault = new WebVault({
  apiBase: import.meta.env.VITE_API_BASE ?? '',
  // Self-hosted: the connect page is this server's, on this origin. Set
  // VITE_MELAIO_BASE only to send it somewhere else.
  melaioBase: import.meta.env.VITE_MELAIO_BASE ?? '',
  redirect: `${window.location.origin}/`,
  store: browserStore(window.localStorage),
  scratch: browserStore(window.sessionStorage),
});

createRoot(document.getElementById('root')!).render(<App vault={vault} />);
