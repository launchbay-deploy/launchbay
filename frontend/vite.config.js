import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  test: {
    // The logic worth testing here is pure: which version is newest, which
    // targets a release is missing from, what state a matrix cell is in. None
    // of it touches the DOM, so there is no environment to set up.
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
})
