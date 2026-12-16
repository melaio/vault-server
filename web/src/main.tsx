import { createRoot } from 'react-dom/client';
import { App } from './App.tsx';
import { initLang } from './i18n.ts';
import { browserStore } from './lib/store.ts';
import { WebVault } from './lib/vault.ts';
import { SharePage, takeShareLink } from './share.tsx';
import './styles.css';

const apiBase = import.meta.env.VITE_API_BASE ?? '';
const root = createRoot(document.getElementById('root')!);

// P126, US-P126.2.1: a share link's page comes first. Its key is read and
// taken out of the address bar at once, and no vault, store or token is made
// for it: it keeps nothing in this browser (not even the language picked).
const share = takeShareLink(window.location, window.history);
if (share) {
  root.render(<SharePage link={share.link} base={apiBase} />);
} else {
  const vault = new WebVault({
    apiBase,
    // Self-hosted: the connect page is this server's, on this origin. Set
    // VITE_MELAIO_BASE only to send it somewhere else.
    melaioBase: import.meta.env.VITE_MELAIO_BASE ?? '',
    redirect: `${window.location.origin}/`,
    store: browserStore(window.localStorage),
    scratch: browserStore(window.sessionStorage),
  });

  // US-SH3.1.1 AC7: the language picked last time.
  initLang(window.localStorage);

  root.render(<App vault={vault} />);
}
