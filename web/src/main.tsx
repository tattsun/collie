import { render } from 'preact'
import './styles.css'
import './themes.css'
import { App } from './App'
import { start } from './boot'
import { stopPageZoom } from './pageZoom'
import { installed, isTouch } from './util'

if ('serviceWorker' in navigator && window.isSecureContext) {
  navigator.serviceWorker.register('/sw.js').catch(() => {})
}

stopPageZoom({
  app: installed(),
  touch: isTouch,
  root: document.documentElement,
  viewport: document.querySelector<HTMLMetaElement>('meta[name="viewport"]'),
  view: window.visualViewport,
  touchAction: CSS.supports('touch-action', 'pan-x pan-y'),
  onGesture: (type, f) => document.addEventListener(type, f, { passive: false }),
})

render(<App />, document.getElementById('app')!)
start()
