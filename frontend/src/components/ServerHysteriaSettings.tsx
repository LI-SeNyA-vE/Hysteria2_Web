import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Gauge, LockKeyhole, Network, Radio, SlidersHorizontal } from 'lucide-react'
import { ApiError } from '@/api/client'
import { CertificateDNSFields } from '@/components/CertificateDNSFields'
import { getCertificateDNS, getNodeConfig, saveNodeConfig, getServerACME, issueServerACME } from '@/api/servers'
import { getHysteriaStatus, installHysteria, reloadConfig, regenerateCert, startHysteria, stopHysteria } from '@/api/hysteria'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { HysteriaTransportFields } from '@/components/HysteriaTransportFields'
import { copyToClipboard } from '@/lib/utils'
import type { HysteriaConfig, Server } from '@/types'

export const HYSTERIA_SECTIONS = [
  { id: 'connection', label: 'Подключение', icon: Network, description: 'Порт сервера и параметры, которые попадут в ссылки подключения.' },
  { id: 'speed', label: 'Скорость', icon: Gauge, description: 'Лимиты полосы, управление перегрузкой и встроенный спидтест.' },
  { id: 'udp', label: 'UDP', icon: Radio, description: 'Переадресация UDP-трафика приложений внутри туннеля.' },
  { id: 'quic', label: 'QUIC', icon: SlidersHorizontal, description: 'Для обычной работы оставь поля пустыми, а переключатели выключенными. Hysteria применит штатные значения, указанные в полях.' },
  { id: 'service', label: 'Служба и TLS', icon: LockKeyhole, description: 'Состояние Hysteria2 и отпечаток сертификата этого сервера.' },
] as const

export type HysteriaSection = typeof HYSTERIA_SECTIONS[number]['id']
type Section = 'overview' | HysteriaSection

export function ServerHysteriaSettings({ server, section }: { server: Server; section: Section }) {
  const qc = useQueryClient()
  const configKey = ['node-config', server.id]
  const config = useQuery({ queryKey: configKey, queryFn: () => getNodeConfig(server.id), enabled: section !== 'overview' })
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: configKey })
    void qc.invalidateQueries({ queryKey: ['servers'] })
    void qc.invalidateQueries({ queryKey: ['hysteria-status'] })
  }

  return (
    <div hidden={section === 'overview'} className="min-w-0">
      {section !== 'overview' && config.isPending && <p className="text-sm text-dim">Загружаем настройки…</p>}
      {section !== 'overview' && config.isError && <p role="alert" className="text-sm text-danger">{config.error.message}</p>}
      {config.data && (
        <SettingsForm server={server} initialConfig={config.data} currentPin={config.data.certSha256} section={section} onSaved={refresh} />
      )}
    </div>
  )
}

type Draft = Omit<HysteriaConfig, 'certSha256' | 'port'> & { port: string }

function toDraft(config: HysteriaConfig): Draft {
  return {
    port: String(config.port), obfsPassword: config.obfsPassword, masqueradeUrl: config.masqueradeUrl,
    bandwidthUp: config.bandwidthUp, bandwidthDown: config.bandwidthDown, sni: config.sni,
    transport: config.transport ?? {},
  }
}

function SettingsForm({ server, initialConfig, currentPin, section, onSaved }: {
  server: Server
  initialConfig: HysteriaConfig
  currentPin: string
  section: Section
  onSaved: () => void
}) {
  const [baseline, setBaseline] = useState(() => toDraft(initialConfig))
  const [draft, setDraft] = useState(baseline)
  const [saved, setSaved] = useState(false)
  const dirty = JSON.stringify(draft) !== JSON.stringify(baseline)
  const port = Number(draft.port)
  const validPort = Number.isInteger(port) && port > 0 && port <= 65535
  const metadata = HYSTERIA_SECTIONS.find(item => item.id === section)
  const transport = draft.transport ?? {}
  const hasBandwidthLimit = [draft.bandwidthUp, draft.bandwidthDown].some(v => v.trim() !== '' && v.trim() !== '0')
  const bandwidthConflict = hasBandwidthLimit && !!transport.ignoreClientBandwidth

  function update(patch: Partial<Draft>) {
    setDraft(current => ({ ...current, ...patch }))
    setSaved(false)
    save.reset()
  }

  const save = useMutation({
    mutationFn: (next: Draft) => saveNodeConfig(server.id, { ...next, port: Number(next.port) }),
    onSuccess: (_, next) => {
      setBaseline(next)
      setSaved(true)
      onSaved()
    },
  })

  const suggestedPort = save.error instanceof ApiError ? save.error.suggestedPort : undefined

  return (
    <div>
      {metadata && (
        <header className="mb-5">
          <h3 className="text-[20px] font-semibold tracking-tight text-text">{metadata.label}</h3>
          <p className="mt-1.5 max-w-prose text-[13px] leading-relaxed text-dim">{metadata.description}</p>
        </header>
      )}
      <fieldset disabled={save.isPending} className="min-w-0">
        {section === 'connection' && (
          <div className="grid gap-4 sm:grid-cols-2">
            <Input id="settings-port" label="Порт UDP" type="number" min={1} max={65535}
              value={draft.port} onChange={e => update({ port: e.target.value })}
              tooltip="Hysteria обычно слушает 443/UDP. Другой порт нужен, если стандартный занят или недоступен. При смене открой новый порт у хостинга и в фаерволе." />
            <Input id="settings-sni" label="Имя сервера в TLS (SNI)" placeholder="vpn.example.com"
              value={draft.sni} onChange={e => update({ sni: e.target.value })}
              tooltip="Имя, которое клиент указывает при TLS-подключении. Если VPN подключается по IP, оставь пустым. Для доменного сертификата используй своё имя из сертификата." />
            <div className="flex items-end gap-2">
              <Input id="settings-obfs" label="Пароль Salamander" type="password" autoComplete="new-password"
                value={draft.obfsPassword} onChange={e => update({ obfsPassword: e.target.value })}
                tooltip="Должен совпадать у клиента и сервера. Пустое поле отключает Salamander. Генератор заполняет поле, а настройки применяются после сохранения." />
              <Button size="sm" variant="outline" type="button" className="h-10 shrink-0" onClick={() => {
                const bytes = crypto.getRandomValues(new Uint8Array(16))
                const obfsPassword = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
                update({ obfsPassword })
              }}>Сгенерировать</Button>
            </div>
            <Input id="settings-masquerade" label="URL фонового сайта" placeholder="https://example.com"
              value={draft.masqueradeUrl} onChange={e => update({ masqueradeUrl: e.target.value })}
              tooltip="Откуда брать страницу для обычного запроса к VPN-серверу по HTTP/3. На скорость VPN не влияет. Если страница не нужна или включён Salamander, поле можно оставить пустым." />
            <p className="text-[12px] leading-relaxed text-dim sm:col-span-2">После смены порта, пароля Salamander или SNI импортируй новую ссылку подключения.</p>
          </div>
        )}
        {section === 'speed' && (
          <div className="mb-5 grid gap-4 border-b border-white/10 pb-5 sm:grid-cols-2">
            <Input id="bandwidth-up" label="Сервер → клиент" placeholder="100 mbps"
              value={draft.bandwidthUp} onChange={e => update({ bandwidthUp: e.target.value })}
              tooltip="Предел скорости скачивания у клиента." />
            <Input id="bandwidth-down" label="Клиент → сервер" placeholder="100 mbps"
              value={draft.bandwidthDown} onChange={e => update({ bandwidthDown: e.target.value })}
              tooltip="Предел скорости отдачи у клиента." />
            <p className="text-[12px] leading-relaxed text-dim sm:col-span-2">Лимиты действуют при Brutal. Пустое поле оставляет направление без лимита сервера.</p>
          </div>
        )}
        {(section === 'speed' || section === 'udp' || section === 'quic') && (
          <HysteriaTransportFields section={section} value={transport} onChange={transport => update({ transport })} hasBandwidthLimit={hasBandwidthLimit} />
        )}
      </fieldset>
      {section === 'service' && <ServiceAndTLS server={server} pin={currentPin} sni={baseline.sni} onChanged={onSaved} />}
      {(dirty || saved || save.isError || (section !== 'service' && section !== 'overview')) && (
        <div className="sticky -bottom-1 mt-6 border-t border-white/10 bg-[#18181f] py-3.5">
          {save.isError && <p role="alert" className="mb-3 text-[13px] text-danger">{save.error.message}</p>}
          {suggestedPort && (
            <Button size="sm" onClick={() => update({ port: String(suggestedPort) })}>
              Подставить UDP {suggestedPort}
            </Button>
          )}
          {dirty && !validPort && <p role="alert" className="mb-3 text-[13px] text-danger">Укажи порт от 1 до 65535 в разделе «Подключение».</p>}
          {bandwidthConflict && <p role="alert" className="mb-3 text-[13px] text-danger">Отключи игнорирование полосы клиента или очисти лимиты в разделе «Скорость».</p>}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p aria-live="polite" className="text-[12px] text-dim">
              {saved ? 'Сохранено. Сервер применит настройки при синхронизации.' : dirty ? 'Есть несохранённые изменения' : 'Все изменения сохранены'}
            </p>
            <div className="flex gap-2">
              {dirty && <Button size="sm" variant="ghost" disabled={save.isPending} onClick={() => { setDraft(baseline); save.reset() }}>Отменить правки</Button>}
              <Button size="sm" loading={save.isPending} disabled={!dirty || !validPort || bandwidthConflict} onClick={() => save.mutate(draft)}>
                Сохранить настройки
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

function ServiceAndTLS({ server, pin, sni, onChanged }: { server: Server; pin: string; sni: string; onChanged: () => void }) {
  const local = server.role === 'main_node1'
  const entry = server.role === 'node1'
  const [copied, setCopied] = useState(false)
  const status = useQuery({ queryKey: ['hysteria-status'], queryFn: getHysteriaStatus, enabled: local, refetchInterval: 5_000 })
  const action = useMutation({
    mutationFn: async (operation: 'install' | 'start' | 'stop' | 'reload' | 'cert') => {
      const operations = { install: installHysteria, start: startHysteria, stop: stopHysteria, reload: reloadConfig, cert: regenerateCert }
      await operations[operation]()
    },
    onSuccess: (_, operation) => {
      onChanged()
      if (operation === 'cert') void qc.invalidateQueries({ queryKey: acmeKey })
    },
  })
  const qc = useQueryClient()
  const acmeKey = ['server-acme', server.id]
  const acme = useQuery({
    queryKey: acmeKey,
    queryFn: () => getServerACME(server.id),
    enabled: local || entry,
    refetchInterval: query => query.state.data?.state === 'issuing' ? 2000 : 60_000,
  })
  const acmeState = acme.data?.state
  useEffect(() => {
    if (acmeState === 'active') void qc.invalidateQueries({ queryKey: ['node-config', server.id] })
  }, [acmeState, qc, server.id])
  const identity = sni || server.publicIp
  const [domainDraft, setDomainDraft] = useState<string | null>(null)
  const domain = domainDraft ?? (entry ? '' : identity)
  const fixedDomain = entry ? acme.data?.domain.split('.').slice(1).join('.') : acmeState === 'active' ? acme.data?.domain : undefined
  const dnsDomain = (fixedDomain || domain).trim().toLowerCase()
  const dns = useMutation({ mutationFn: (name: string) => getCertificateDNS(server.id, name) })
  const current = dns.variables === dnsDomain
  const checked = current && dns.data?.ok
  const dnsFields = (
    <CertificateDNSFields id={server.id} domain={dnsDomain} wildcard={entry}
      result={current ? dns.data : undefined} pending={current && dns.isPending}
      error={current ? dns.error?.message : undefined} check={() => dns.mutate(dnsDomain)} />
  )
  const issue = useMutation({
    mutationFn: () => issueServerACME(server.id, domain.trim()),
    onSuccess: data => { qc.setQueryData(acmeKey, data); onChanged() },
  })
  const service = status.data
  const certificate = acme.data
  const expiresAt = certificate?.certExpiry ? new Date(certificate.certExpiry) : null
  const daysLeft = expiresAt ? (expiresAt.getTime() - Date.now()) / 86_400_000 : null

  return (
    <div className="space-y-5">
      <div className="rounded-xl border border-white/10 bg-white/[0.025] p-4">
        <p className="font-medium text-text">{service ? service.running ? 'Работает' : service.installed ? 'Остановлена' : 'Не установлена' : server.hy2Running ? 'Работает' : 'Не запущена'}</p>
        {(service?.version || server.hy2Version) && <p className="mt-1 text-[13px] text-dim">{service?.version || server.hy2Version}</p>}
        {local && service && (
          <div className="mt-3 flex flex-wrap gap-2">
            {!service.installed ? (
              <Button size="sm" disabled={action.isPending} onClick={() => action.mutate('install')}>Установить</Button>
            ) : (
              <>
                <Button size="sm" disabled={action.isPending} onClick={() => action.mutate(service.running ? 'stop' : 'start')}>{service.running ? 'Остановить' : 'Запустить'}</Button>
                {service.running && <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => action.mutate('reload')}>Перезагрузить</Button>}
              </>
            )}
          </div>
        )}
      </div>
      <div>
        {expiresAt && daysLeft !== null && (
          <dl className="mb-4 space-y-1.5 text-[13px] text-sub">
            {certificate?.certIssuer && <div><dt className="inline text-dim">Кем выдан </dt><dd className="inline">{certificate.certIssuer}</dd></div>}
            <div>
              <dt className="inline text-dim">Действует до </dt>
              <dd className="inline">
                {expiresAt.toLocaleDateString('ru-RU')} · {daysLeft <= 0 ? 'Срок истёк' : daysLeft < 1 ? 'Меньше суток' : `Осталось дней: ${Math.floor(daysLeft)}`}
              </dd>
            </div>
            <div>
              <dt className="inline text-dim">Продление </dt>
              <dd className="inline">{certificate?.certSource === 'panel' ? 'Панель (ACME)' : certificate?.certSource === 'external' ? 'Внешняя служба' : 'Вручную'}</dd>
            </div>
          </dl>
        )}
        <div className="flex gap-2">
          <Input id="server-cert-pin" label="Отпечаток сертификата" value={pin} placeholder="Пока отсутствует" tooltip="Отпечаток позволяет клиенту проверить подлинность сервера. После перевыпуска нужно обновить профили со старым отпечатком." readOnly className="font-mono text-[12px]" />
          {pin && <Button aria-label="Скопировать отпечаток" variant="outline" size="icon" className="shrink-0 self-end"
            onClick={async () => { await copyToClipboard(pin); setCopied(true); setTimeout(() => setCopied(false), 2000) }}>
            {copied ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
          </Button>}
        </div>
        {local && acme.data && !acme.data.managedTls && (
          <div className="mt-3 space-y-3">
            <p className="text-[13px] leading-relaxed text-dim">Перевыпуск меняет сертификат и его отпечаток. При следующем подключении профили со старым отпечатком отклонят сервер, пока пользователь не обновит ссылку или подписку. Пароли пользователей сохранятся.</p>
            <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => {
              if (window.confirm('Профили со старым отпечатком перестанут подключаться, пока пользователи не получат новую ссылку. Перевыпустить сертификат?')) action.mutate('cert')
            }}>Перевыпустить сертификат</Button>
          </div>
        )}
      </div>
      {entry && (
        <section className="space-y-3 border-t border-white/10 pt-4">
          <h4 className="text-sm font-semibold text-text">Сертификаты входных узлов</h4>
          {certificate?.domain ? (
            <>
              <p className="break-all font-mono text-sm text-text">{certificate.domain}</p>
              {dnsFields}
              {certificate.state === 'active' && !certificate.error && (
                <p className="text-[13px] text-success">Автопродление включено. Обнови подписку или заново импортируй одиночную ссылку.</p>
              )}
              {certificate.state === 'issuing' && !certificate.error && <p role="status">Узел получает сертификат…</p>}
            </>
          ) : certificate && !certificate.error && (
            <>
              <p className="text-[13px] leading-relaxed text-sub">Одна настройка для всех текущих и новых узлов 1. Каждый узел получит свой сертификат Let's Encrypt. До включения обнови панели на узлах.</p>
              <Input id="node-tls-zone" label="Поддомен для узлов" value={domain} placeholder="vpn.example.com"
                tooltip="Выбери отдельный поддомен без звёздочки. После включения он закрепится за входными узлами."
                onChange={event => { dns.reset(); issue.reset(); setDomainDraft(event.target.value) }} />
              {dnsFields}
              <p className="text-[13px] text-warning">При смене сертификата узел перезапустит Hysteria. Пользователям нужно будет обновить подписку или получить новую ссылку.</p>
              <Button size="sm" variant="outline" type="button" loading={issue.isPending} disabled={!checked}
                onClick={() => { if (window.confirm(`Закрепить ${domain.trim()} за всеми входными узлами и включить автоматический выпуск?`)) issue.mutate() }}>
                Включить для всех входных узлов
              </Button>
              <p className="text-[12px] text-dim">Включая выпуск, ты принимаешь <a href="https://letsencrypt.org/repository/" target="_blank" rel="noreferrer" className="underline">условия Let's Encrypt</a>.</p>
            </>
          )}
          {(issue.error || acme.error || certificate?.error) && <p role="alert" className="text-[13px] text-danger">{issue.error?.message ?? acme.error?.message ?? certificate?.error}</p>}
        </section>
      )}
      {local && (
        <section className="space-y-3 border-t border-white/10 pt-4">
          <h4 className="text-sm font-semibold text-text">Выпуск сертификата Let's Encrypt</h4>
          {acme.data?.state === 'active' ? (
            <>
              <p className="text-[13px] text-success">Автообновление включено для {acme.data.domain}.</p>
              {dnsFields}
            </>
          ) : (
            <>
              <Input id="server-acme-domain" label="Домен для сертификата" value={domain} onChange={event => { dns.reset(); issue.reset(); setDomainDraft(event.target.value) }}
                tooltip="Имя должно совпадать с адресом подключения или сохранённым SNI. Выпуск не меняет текущий сертификат до успешной проверки." />
              {dnsFields}
              <Button size="sm" variant="outline" type="button" loading={issue.isPending}
                disabled={!checked || acme.data?.state === 'issuing' || !acme.data}
                onClick={() => issue.mutate()}>
                {acme.data?.state === 'issuing' ? 'Проверяем домен…' : 'Выпустить сертификат'}
              </Button>
              <p className="text-[12px] text-dim">Запуская выпуск, ты принимаешь <a href="https://letsencrypt.org/repository/" target="_blank" rel="noreferrer" className="underline">условия Let's Encrypt</a>.</p>
            </>
          )}
          {(issue.error || acme.error || acme.data?.error) && <p role="alert" className="text-[13px] text-danger">{issue.error?.message ?? acme.error?.message ?? acme.data?.error}</p>}
        </section>
      )}
      {(status.isError || action.isError) && <p role="alert" className="text-[13px] text-danger">{action.error?.message ?? status.error?.message}</p>}
    </div>
  )
}
