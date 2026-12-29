import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function formatBytes(gb: number): string {
  if (gb === 0) return '0 Б'
  if (gb < 1 / 1024 ** 2) return Math.round(gb * 1024 ** 3) + ' Б'
  if (gb < 1 / 1024) return `${(gb * 1024 * 1024).toFixed(0)} КиБ`
  if (gb < 1) return `${(gb * 1024).toFixed(1)} МиБ`
  if (gb < 1024) return `${gb.toFixed(1)} ГиБ`
  return `${(gb / 1024).toFixed(2)} ТиБ`
}

export function copyToClipboard(text: string): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) {
    return navigator.clipboard.writeText(text)
  }
  // fallback for HTTP (non-secure context)
  return new Promise((resolve, reject) => {
    const el = document.createElement('textarea')
    el.value = text
    el.style.position = 'fixed'
    el.style.left = '-9999px'
    el.style.top = '-9999px'
    const host = document.querySelector('dialog[open]') ?? document.body
    host.appendChild(el)
    el.focus()
    el.select()
    const ok = document.execCommand('copy')
    el.remove()
    if (ok) resolve()
    else reject(new Error('Не удалось скопировать'))
  })
}
