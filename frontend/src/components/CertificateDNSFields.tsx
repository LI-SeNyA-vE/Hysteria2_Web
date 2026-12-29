import { useState } from 'react'
import { Check, Copy, RefreshCw } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { getCertificateDNS, type CertificateDNS } from '@/api/servers'
import { copyToClipboard } from '@/lib/utils'
import { Button } from './ui/button'

function DNSValue({ label, value }: { label: string; value: string }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')
  async function copy() {
    try {
      await copyToClipboard(value)
      setState('copied')
    } catch {
      setState('failed')
    }
    setTimeout(() => setState('idle'), 1800)
  }
  return (
    <div className="flex items-center gap-2">
      <dt className="w-20 shrink-0 text-sub">{label}</dt>
      <dd className="flex min-w-0 flex-1 items-center justify-between gap-2">
        <code className="select-all break-all text-text">{value}</code>
        <button type="button" className="shrink-0 rounded p-1.5 text-sub hover:text-text"
          aria-label={`Скопировать ${label}`} onClick={copy}>
          {state === 'copied' ? <Check size={16} className="text-success" /> : <Copy size={16} />}
        </button>
        {state === 'failed' && <span role="alert">Скопируй вручную</span>}
      </dd>
    </div>
  )
}

interface Props {
  id: number | 'nodes'
  domain: string
  wildcard: boolean
  result?: CertificateDNS
  pending: boolean
  error?: string
  check: () => void
}

export function CertificateDNSFields({ id, domain, wildcard, result, pending, error, check }: Props) {
  const info = useQuery({ queryKey: ['certificate-dns', id], queryFn: () => getCertificateDNS(id), retry: false })
  const addresses = result?.expected ?? info.data?.expected ?? []
  const name = wildcard ? '*.' + domain : domain
  const valid = domain.length <= (wildcard ? 231 : 253) && domain.includes('.') &&
    !/^[0-9.]+$/.test(domain) && domain.split('.').every(part => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part))
  const suffix = domain.slice(domain.indexOf('.') + 1)
  return (
    <div className="space-y-2 rounded-xl border border-white/10 bg-white/[0.025] p-4 text-[13px] leading-relaxed text-sub">
      <h5 className="font-medium text-text">DNS у регистратора</h5>
      <p>Добавь запись для {wildcard ? 'всех входных узлов' : 'домена панели'}. {wildcard && 'Запись должна вести на Main.'} TTL оставь по умолчанию.</p>
      {valid ? (
        <>
          <dl className="space-y-1">
            <DNSValue key={name} label="Имя" value={name} />
            {addresses.map(ip => <DNSValue key={ip} label={ip.includes(':') ? 'AAAA' : 'A'} value={ip} />)}
          </dl>
          {suffix.includes('.') && <p className="break-words">Если регистратор сам добавляет <code>.{suffix}</code>, в поле имени введи <code className="text-text">{name.slice(0, -suffix.length - 1)}</code>.</p>}
          {addresses.length > 1 && <p>Достаточно одной записи. Добавляй AAAA, только если Main доступен по IPv6.</p>}
        </>
      ) : <p className="text-text">Укажи имя без протокола и порта, например {wildcard ? '*.vpn.example.com' : 'panel.example.com'}.</p>}
      {info.isPending && !result && <p>Определяем адрес Main…</p>}
      <div className="flex flex-wrap items-center gap-3 pt-1">
        <Button type="button" size="sm" variant="outline" disabled={!valid || pending} loading={pending} onClick={check}>
          {!pending && <RefreshCw size={14} />}Проверить DNS
        </Button>
        <div aria-live="polite" className="min-w-0 flex-1 basis-44 break-words">
          {pending ? 'Проверяем…' : result ? (
            <p className={result.ok ? 'text-success' : 'text-danger'}>
              {result.message} {result.actual.length > 0 && <span className="break-all">{result.actual.join(', ')}</span>}
            </p>
          ) : <p className="text-danger">{error ?? info.error?.message}</p>}
        </div>
      </div>
      <p>Для выпуска и продления открой TCP 80 на Main. Проверка DNS не проверяет доступность порта.</p>
    </div>
  )
}
