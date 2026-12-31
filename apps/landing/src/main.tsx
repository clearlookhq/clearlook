import { createRoot } from 'react-dom/client'
import { MotionConfig } from 'motion/react'
import { Home } from './Home'
import './landing.css'
import './card'
import { startSmooth } from './smooth'
import { serveSample } from './sample'
import { keepPrerendered } from './later'

// the app window on this page asks /api questions; the sample site answers them in the page
serveSample()

startSmooth()

keepPrerendered()

createRoot(document.getElementById('root')!).render(
  <MotionConfig reducedMotion="user">
    <Home />
  </MotionConfig>,
)
