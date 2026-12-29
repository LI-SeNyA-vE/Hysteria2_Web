import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { HYSTERIA_SECTIONS, type HysteriaSection } from '@/lib/serverSections'
import { ApiError } from '@/api/client'
import { Link } from 'react-router-dom'
import { getNodeConfig, saveNodeConfig, getServerACME } from '@/api/servers'
import { getHysteriaStatus, installHysteria, reloadConfig, regenerateCert, startHysteria, stopHysteria } from '@/api/hysteria'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { HysteriaTransportFields } from '@/components/HysteriaTransportFields'
import { copyToClipboard } from '@/lib/utils'
import type { HysteriaConfig, Server } from '@/types'

type Section = 'overview' | HysteriaSection

export function ServerHysteriaSettings({ server, section }: { server: Server; section: Section }) {
  const qc = useQueryClient()
  const configKey = ['node-config', server.id]
  const config = useQuery({ queryKey: configKey, queryFn: () => getNodeConfig(server.id), enabled: section !== 'overview' })
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: configKey })
    void qc.invalidateQueries({ queryKey: ['servers'] })
    void qc.invalidateQueries({ queryKey: ['hysteria-status'] })
    void qc.invalidateQueries({ queryKey: ['stats'] })
    void qc.invalidateQueries({ queryKey: ['domains'] })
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
          <p className="mt-1.5 max-w-prose text-[13px] leading-relaxed text-sub">{metadata.description}</p>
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
          <div className="mb-5 grid gap-4 border-b border-line pb-5 sm:grid-cols-2">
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
      {section === 'service' && <ServiceAndTLS server={server} pin={currentPin} onChanged={onSaved} />}
      {(dirty || saved || save.isError || (section !== 'service' && section !== 'overview')) && (
        <div className="sticky -bottom-1 mt-6 border-t border-line bg-layer py-3.5">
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
            <div className="flex flex-wrap gap-2">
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

function ServiceAndTLS({ server, pin, onChanged }: { server: Server; pin: string; onChanged: () => void }) {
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
  const service = local && status.isSuccess ? status.data : undefined
  const certificate = acme.data
  const expiresAt = certificate?.certExpiry ? new Date(certificate.certExpiry) : null
  const daysLeft = expiresAt ? (expiresAt.getTime() - Date.now()) / 86_400_000 : null

  return (
    <div className="space-y-5">
      <div className="rounded-xl border border-line bg-elevated p-4">
        <p className="font-medium text-text">{service ? service.running ? 'Работает' : service.installed ? 'Остановлена' : 'Не установлена' : (local && status.isError) || server.connectionStatus !== 'online' ? 'Нет свежего отчёта' : server.hy2Running ? 'Работает' : 'Не запущена'}</p>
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
            <p className="text-[13px] leading-relaxed text-sub">Перевыпуск меняет сертификат и его отпечаток. При следующем подключении профили со старым отпечатком отклонят сервер, пока пользователь не обновит ссылку или подписку. Пароли пользователей сохранятся.</p>
            <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => {
              if (window.confirm('Профили со старым отпечатком перестанут подключаться, пока пользователи не получат новую ссылку. Перевыпустить сертификат?')) action.mutate('cert')
            }}>Перевыпустить сертификат</Button>
          </div>
        )}
      </div>
      {(entry || local) && (
        <section className="space-y-2 border-t border-line pt-4 text-sm">
          {certificate?.domain && <p className="break-all text-sub">{certificate.domain}</p>}
          {certificate?.state === 'active' && !certificate.error && <p className="text-success">Автопродление включено</p>}
          {certificate?.state === 'issuing' && !certificate.error && <p role="status">Выпускаем сертификат…</p>}
          {(acme.error || certificate?.error) && <p role="alert" className="text-danger">{acme.error?.message ?? certificate?.error}</p>}
          <Link className="inline-block text-accent hover:underline" to={entry ? '/settings#node-domains' : '/settings#main-domain'}>Настроить домен и сертификаты</Link>
        </section>
      )}
      {(status.isError || action.isError) && <p role="alert" className="text-[13px] text-danger">{action.error?.message ?? status.error?.message}</p>}
    </div>
  )
}
