import fs from 'node:fs'
import path from 'node:path'

const srcDir = path.resolve(import.meta.dirname, '..', 'dist')
const destDir = path.resolve(import.meta.dirname, '..', '..', 'internal', 'webui', 'dist')

fs.rmSync(destDir, { recursive: true, force: true })
fs.mkdirSync(destDir, { recursive: true })
fs.cpSync(srcDir, destDir, { recursive: true })
fs.writeFileSync(path.join(destDir, '.gitkeep'), '')
console.log(`Synced ${srcDir} -> ${destDir}`)
