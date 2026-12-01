import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import App from './App.tsx'
import './index.css'
import { publicAuthenticationApi } from './api/config'
import { OidcAuthProvider } from './auth/OidcAuthProvider'
import { PasswordAuthProvider } from './auth/PasswordAuthProvider'

const root = ReactDOM.createRoot(document.getElementById('root')!)

// Sign-in is configured on the API only; ask it which method to use before
// rendering anything that needs a session.
async function start() {
  let config
  try {
    config = await publicAuthenticationApi.getAuthConfig()
  } catch (error) {
    console.error('Failed to load sign-in configuration:', error)
    root.render(
      <div className="flex items-center justify-center h-screen text-ui text-dim">
        Could not reach the LaunchBay API. Check that it is running and reload.
      </div>,
    )
    return
  }

  root.render(
    <React.StrictMode>
      <BrowserRouter>
        {config.sign_in_method === 'oidc' ? (
          <OidcAuthProvider config={config}>
            <App />
          </OidcAuthProvider>
        ) : (
          <PasswordAuthProvider>
            <App />
          </PasswordAuthProvider>
        )}
      </BrowserRouter>
    </React.StrictMode>,
  )
}

void start()
