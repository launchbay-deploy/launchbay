/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_BACKEND_URL: string
  /** Stamped by the image build from CI's version. Unset in local dev. */
  readonly VITE_APP_VERSION?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}

// Filled in at container start by entrypoint.sh (see public/config.js).
interface Window {
  ENV?: {
    BACKEND_URL?: string
  }
}
