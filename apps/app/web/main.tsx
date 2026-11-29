import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './app.css'
import { App, SlowBadge } from './App'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
    <SlowBadge />
  </StrictMode>,
)

// the service worker shows alerts as notifications (phone push); it caches nothing
if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {})
