import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { readdirSync, readFileSync, writeFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = fileURLToPath(new URL('.', import.meta.url))
const outDir = resolve(here, '../internal/webui/dist')

function listFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    return statSync(p).isDirectory() ? listFiles(p) : [p]
  })
}

// After the build: stamp the service worker with a build id and the list of
// app-shell files to precache, and keep dist/.gitkeep so `go build` works
// from a clean checkout. sw.js is read from public/ and written last, so it
// does not depend on when Vite copies the public directory.
function reqboxPostBuild(): Plugin {
  const publicDir = resolve(here, 'public')
  let bundleFiles: string[] = []
  return {
    name: 'reqbox-post-build',
    apply: 'build',
    writeBundle(_opts, bundle) {
      bundleFiles = Object.keys(bundle).map((f) => '/' + f)
    },
    closeBundle() {
      if (!bundleFiles.length) return // build failed
      const publicFiles = listFiles(publicDir).map((f) => '/' + relative(publicDir, f).split('\\').join('/'))
      const files = [...new Set([...bundleFiles, ...publicFiles])]
        .filter((f) => f !== '/sw.js' && f !== '/index.html' && !f.endsWith('.map') && !f.endsWith('.svg'))
        .sort()
      const sw = readFileSync(join(publicDir, 'sw.js'), 'utf8')
        .replace('__BUILD_ID__', Date.now().toString(36))
        .replace("'__PRECACHE__'", JSON.stringify(['/', ...files]))
      writeFileSync(join(outDir, 'sw.js'), sw)
      writeFileSync(join(outDir, '.gitkeep'), '')
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), reqboxPostBuild()],
  build: {
    outDir,
    emptyOutDir: true,
    chunkSizeWarningLimit: 800,
  },
  server: {
    proxy: { '/api': 'http://localhost:3000' },
  },
})
