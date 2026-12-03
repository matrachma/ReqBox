import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App'
import { watchTheme } from './lib/theme'

// The inline script in index.html already applied the theme; this keeps it
// live (e.g. following the OS while the preference is "system").
watchTheme()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

// Service workers need a secure context: http://localhost qualifies, plain
// http on a LAN IP does not (the app still works, just without offline shell).
if ('serviceWorker' in navigator && import.meta.env.PROD && window.isSecureContext) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch(() => {})
  })
}
