import { createRoot } from 'react-dom/client'
import { MotionConfig } from 'motion/react'
import { Home } from './Home'
import './landing.css'
import { startSmooth } from './smooth'
import { serveSample } from './sample'

// the app window on this page asks /api questions; the sample site answers them in the page
serveSample()

startSmooth()

createRoot(document.getElementById('root')!).render(
  <MotionConfig reducedMotion="user">
    <Home />
  </MotionConfig>,
)
