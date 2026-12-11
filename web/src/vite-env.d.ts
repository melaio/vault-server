/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Where /api lives; empty for this origin. */
  readonly VITE_API_BASE?: string;
  /** Where the connect page lives; empty (the default) for this origin. */
  readonly VITE_MELAIO_BASE?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
