import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, ChevronRight, Globe, KeyRound, Lock, Plus, QrCode, Search, Send, Settings2, Trash2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { ApiError } from '@/api/client'
import { createProxy, getAccess, getProxies, updateProxy, type Protocol, type ProxyInfo } from '@/api/proxies'
import { getServers } from '@/api/servers'
import { Button } from '@/components/ui/button'
import { Card, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Select } from '@/components/ui/select'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { copyToClipboard, formatBytes } from '@/lib/utils'
import type { Server } from '@/types'

const protocols = { mtproto: 'Telegram · MTProto', socks5: 'SOCKS5', http: 'HTTP', https: 'HTTPS' }
const ports = { mtproto: 8443, socks5: 1080, http: 3128, https: 9443 }
const states: Record<string, string> = {
  pending: 'Ожидает запуска', running: 'Запущен', offline: 'Нет связи', busy: 'Порт занят',
  expired: 'Срок истёк', limit: 'Лимит исчерпан', disabled: 'Отключён', linux: 'Нужен Linux',
  address: 'Проверьте адрес и TLS', error: 'Ошибка запуска',
}
const firewallStates: Record<string, string> = {
  ufw: 'UFW разрешает порт', firewalld: 'firewalld разрешает порт',
  pending: 'Проверяем фаервол', manual: 'Ручное управление на сервере',
  inactive: 'UFW и firewalld не активны', existing: 'Сохранены правила администратора',
  error: 'Ошибка фаервола · проверьте логи', ambiguous: 'Несколько фаерволов или зон · правила сохранены',
}

function PortStatus({ proxy: p, main }: { proxy: ProxyInfo, main: boolean }) {
  const fresh = p.checked && Date.now() - Date.parse(p.checked) < 150000
  const from = main ? 'с ноды' : 'с Main'
  const state = p.autoFirewall ? (firewallStates[p.firewall ?? ''] ?? 'Обновите агент для автонастройки') : 'Ручная настройка порта'
  return <div className="text-xs text-sub mt-1 min-w-32">
    <span>{state} · </span>
    {fresh ? <span title={new Date(p.checked!).toLocaleString('ru')} className={p.reachable ? 'text-success' : 'text-warning'}>
      {p.reachable ? 'TCP доступен ' : 'TCP недоступен '}{from}
    </span> : <span>Нет свежей проверки {from}</span>}
    {fresh && !p.reachable && <p className="text-warning">Проверьте входящий TCP {p.port} у хостинга и ограничения по IP.</p>}
  </div>
}

const label = (s: Server) => s.displayName || (s.name === 'main' ? 'Main' : s.name)

const choices = [
  { kind: 'mtproto', icon: Send, name: 'Telegram', detail: 'MTProto · подключение по ссылке или QR-коду' },
  { kind: 'socks5', icon: Cable, name: 'SOCKS5', detail: 'Для приложений с поддержкой SOCKS5 по TCP' },
  { kind: 'https', icon: Lock, name: 'HTTPS', detail: 'Защищённое подключение через домен Main' },
  { kind: 'http', icon: Globe, name: 'HTTP', detail: 'Для приложений без поддержки HTTPS-прокси' },
] as const

export function Proxies() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ['proxies'] })
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 30000 })
  const list = useQuery({ queryKey: ['proxies'], queryFn: getProxies, refetchInterval: 5000 })
  const action = useMutation({ mutationFn: updateProxy, onSuccess: refresh })
  const [creating, setCreating] = useState<Protocol>()
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<{ id: number, mode: 'access' | 'settings' | 'delete' }>()
  const close = () => setDialog(undefined)
  const servers = nodes.data ?? []
  const byId = new Map(servers.map(s => [s.id, s]))
  const items = list.data ?? []
  const selected = items.find(p => p.id === dialog?.id)
  const term = search.trim().toLowerCase()
  const filtered = items.filter(p => {
    const node = byId.get(p.serverId)
    return [p.name, p.host, p.port, protocols[p.kind], node && label(node)].join(' ').toLowerCase().includes(term)
  })
  return <div className="min-h-screen px-5 py-7 md:px-12 md:py-10">
    <div className="flex items-center justify-between gap-4 flex-wrap mb-7">
      <div>
        <h1 className="text-[22px] font-semibold tracking-[-0.02em] text-text">Прокси</h1>
        <p className="mt-1.5 text-[13px] text-sub">Приложения выходят в интернет напрямую через выбранный сервер.</p>
      </div>
      <Button disabled={!servers.length} onClick={() => setCreating('mtproto')}><Plus size={16}/>Создать прокси</Button>
    </div>
    {[nodes.error, list.error, action.error].map((e, i) => e && <p role="alert" key={i} className="mb-4 text-danger">{e.message}</p>)}
    {list.isPending && <p className="text-sub">Загрузка…</p>}
    {list.data && !items.length && <Card className="overflow-hidden">
      <CardHeader><CardTitle>Выберите тип подключения</CardTitle></CardHeader>
      {choices.map(({ kind, icon: Icon, name, detail }) =>
        <button key={kind} disabled={!servers.length} onClick={() => setCreating(kind)}
          className="flex items-center gap-4 px-7 py-5 border-t border-white/[.06] w-full text-left hover:bg-white/[.035] transition-colors disabled:opacity-50">
          <span className="grid place-items-center rounded-xl bg-[#7c6ff7]/10 text-[#a69efa] size-10 shrink-0"><Icon size={19}/></span>
          <span className="grow">
            <span className="block font-medium text-text">{name}</span>
            <span className="block mt-1 text-[13px] text-sub">{detail}</span>
          </span>
          <ChevronRight className="text-sub shrink-0" size={17}/>
        </button>)}
    </Card>}
    {!!items.length && <>
      <div className="relative mb-5 max-w-[300px]">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-dim pointer-events-none"/>
        <Input aria-label="Поиск прокси" placeholder="Название, сервер, порт или тип" value={search} onChange={e => setSearch(e.target.value)} className="pl-9"/>
      </div>
      <Card className="overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead><tr className="text-xs text-sub uppercase tracking-[.07em]">
            {['Прокси', 'Сервер', 'Трафик и срок', 'Статус', ''].map(h =>
              <th key={h} className="px-4 first:pl-7 py-4 font-semibold">{h || <span className="sr-only">Действия</span>}</th>)}
          </tr></thead>
          <tbody>
            {!filtered.length && <tr><td colSpan={5} className="text-center p-10 text-sub">Ничего не найдено</td></tr>}
            {filtered.map(p => {
              const node = byId.get(p.serverId)
              const running = p.state === 'running'
              const blocked = ['expired', 'limit'].includes(p.state)
              return <tr key={p.id} className="border-t border-white/[.06] hover:bg-white/[.025] transition-colors">
                <td className="pl-7 pr-4 py-5 min-w-36 max-w-60 [overflow-wrap:anywhere]">
                  <div className="font-medium">{p.name}</div>
                  <div className="mt-1 text-xs text-sub">{protocols[p.kind]}</div>
                </td>
                <td className="px-4 py-5 min-w-36 max-w-60 [overflow-wrap:anywhere]">
                  {node ? label(node) : '—'}
                  <div className="mt-1 text-xs text-sub">{p.host || '—'} · TCP {p.port}</div>
                </td>
                <td className="px-4 py-5 whitespace-nowrap text-[13px]">
                  {formatBytes(p.used / 2 ** 30)} <span className="text-dim">/</span> {p.limit ? formatBytes(p.limit / 2 ** 30) : '∞'}
                  <div className="mt-1 text-xs text-sub">{p.expires ? 'До ' + new Date(p.expires).toLocaleString('ru', {dateStyle:'short',timeStyle:'short'}) : 'Бессрочно'}</div>
                </td>
                <td className="px-4 py-5">
                  <Badge dot variant={running ? 'success' : p.state === 'disabled' ? 'muted' : p.state === 'pending' ? 'warning' : 'danger'}>{states[p.state] ?? p.state}</Badge>
                  {running && <PortStatus proxy={p} main={node?.name === 'main'}/>}
                </td>
                <td className="pl-2 pr-6 py-5">
                  <div className="flex items-center justify-end">
                    <Switch className="mr-3 shrink-0" label={'Включить ' + p.name} checked={p.enabled} disabled={blocked || action.isPending}
                      onCheckedChange={enabled => action.mutate({ id: p.id, change: { enabled } })}/>
                    <Button variant="ghost" size="icon" title="Подключить" aria-label={'Подключить ' + p.name} disabled={!running} onClick={() => setDialog({id:p.id, mode:'access'})}>
                      {p.kind === 'mtproto' ? <QrCode size={16}/> : <KeyRound size={16}/>}
                    </Button>
                    <Button variant="ghost" size="icon" title="Порт и фаервол" aria-label={'Настроить ' + p.name} onClick={() => setDialog({id:p.id, mode:'settings'})}><Settings2 size={16}/></Button>
                    <Button variant="ghost" size="icon" title="Удалить" className="hover:!text-danger" aria-label={'Удалить ' + p.name} onClick={() => setDialog({id:p.id, mode:'delete'})}><Trash2 size={16}/></Button>
                  </div>
                </td>
              </tr>
            })}
          </tbody>
        </table>
      </Card>
      <p className="text-[13px] text-sub mt-4">Запуск на ноде занимает до минуты. При потере связи доступ отключается через 90 секунд.</p>
    </>}
    {creating && <Create initial={creating} servers={servers} close={() => setCreating(undefined)} saved={refresh}/>}
    {selected && dialog?.mode === 'access' && <Access id={selected.id} close={close}/>}
    {selected && dialog?.mode === 'settings' && <Settings proxy={selected} close={close} refresh={refresh}/>}
    {selected && dialog?.mode === 'delete' && <Dialog open title={'Удалить прокси «' + selected.name + '»?'} onClose={close}>
      <p className="text-sm text-sub">После синхронизации все устройства потеряют доступ к этому прокси.</p>
      {action.error && <p role="alert" className="text-danger">{action.error.message}</p>}
      <div className="mt-6 flex justify-end gap-3">
        <Button variant="outline" onClick={close}>Отмена</Button>
        <Button variant="danger" loading={action.isPending} onClick={() => action.mutate({id:selected.id}, {onSuccess:close})}>Удалить</Button>
      </div>
    </Dialog>}
  </div>
}

function Settings({ proxy: p, close, refresh }: { proxy: ProxyInfo, close: () => void, refresh: () => Promise<void> }) {
  const [port, setPort] = useState(String(p.port))
  const [auto, setAuto] = useState(p.autoFirewall)
  const edit = !p.enabled || p.state === 'busy'
  const changePort = edit && Number(port) !== p.port
  const save = useMutation({
    mutationFn: () => updateProxy({
      id: p.id,
      change: changePort
        ? { port: Number(port), autoFirewall: auto !== p.autoFirewall ? auto : undefined }
        : { autoFirewall: auto },
    }),
    onSettled: refresh,
    onSuccess: close,
  })
  const alternative = (save.error instanceof ApiError && save.error.suggestedPort) || p.alternative
  return <Dialog open title="Порт и фаервол" description={p.name} onClose={close}>
    <form className="grid gap-5 text-sm text-sub" onSubmit={e => { e.preventDefault(); save.mutate() }}>
      <Input id="port" label="Порт TCP" type="number" disabled={!edit} min={1024} max={65535} required value={edit ? port : p.port}
        hint={edit ? 'После смены порта обновите настройки приложения.' : 'Чтобы изменить порт, отключите прокси.'}
        onChange={e => setPort(e.target.value)}/>
      {edit && !!alternative && <Button variant="outline" type="button" onClick={() => setPort(String(alternative))}>Выбрать порт {alternative}</Button>}
      <Firewall auto={auto} change={setAuto}/>
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
      <div className="flex justify-end gap-3">
        <Button type="button" variant="outline" onClick={close}>Отмена</Button>
        <Button type="submit" disabled={save.isPending || (!changePort && auto === p.autoFirewall)}>Сохранить</Button>
      </div>
    </form>
  </Dialog>
}

function Firewall({ auto, change }: { auto: boolean, change: (value: boolean) => void }) {
  return <div className="border-y border-white/[.07] py-4">
    <div className="flex items-center justify-between gap-4 text-text">
      Настраивать фаервол автоматически
      <Switch label="Настраивать фаервол автоматически" checked={auto} onCheckedChange={change} className="shrink-0"/>
    </div>
    <p className="mt-2 text-[13px]">{auto ? 'Панель откроет TCP-порт для всех IP в активном UFW или firewalld и удалит своё правило при остановке. Ограничения хостинга сохраняются.' : 'Панель уберёт своё правило. Для доступа потребуется открыть порт вручную.'}</p>
  </div>
}

function Warning({ kind }: { kind: Protocol }) {
  if (kind !== 'http' && kind !== 'socks5') return null
  return <p className="text-sm text-warning">Логин и пароль передаются без шифрования. В недоверенной сети используйте HTTPS или MTProto для Telegram.</p>
}

function Create({ initial, servers, close, saved }: { initial: Protocol, servers: Server[], close: () => void, saved: () => void }) {
  const [kind, setKind] = useState<Protocol>(initial)
  const [port, setPort] = useState(String(ports[initial]))
  const [autoFirewall, setAutoFirewall] = useState(true)
  const [id, setId] = useState(servers.find(s => s.supportsProxies && (initial !== 'https' || s.name === 'main'))?.id)
  const node = servers.find(s => s.id === id)
  const create = useMutation({ mutationFn: createProxy, onSuccess: () => { saved(); close() } })
  const suggestion = create.error instanceof ApiError && create.error.suggestedPort
  return <Dialog open title="Новый прокси" onClose={close} className="max-h-[90dvh] overflow-y-auto">
    <form className="grid gap-4 text-sm text-sub" onSubmit={e => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      if (node) create.mutate({ name: String(data.get('name')), kind, autoFirewall, serverId: node.id, port: Number(port), days: Number(data.get('days')), limitGB: Number(data.get('limit')) })
    }}>
      <Input label="Название" id="name" required name="name" maxLength={80} placeholder="Например, Telegram для семьи"/>
      <Select label="Тип прокси" id="protocol" value={kind} onChange={e => {
        const k = e.target.value as Protocol
        setKind(k); setPort(String(ports[k])); create.reset()
        if (k === 'https') setId(servers.find(s => s.name === 'main')?.id)
      }}>{Object.entries(protocols).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>
      <Warning kind={kind}/>
      {kind === 'https' && <p>Для HTTPS нужен доверенный сертификат на домен Main и поддержка HTTPS-прокси в приложении.</p>}
      <Select id="server" label="Сервер" required value={id ?? ''} onChange={e => { setId(Number(e.target.value)); create.reset() }}>
        <option disabled value="">Выберите сервер</option>
        {servers.filter(s => kind !== 'https' || s.name === 'main').map(s => <option key={s.id} value={s.id} disabled={!s.supportsProxies}>{label(s)} · {s.publicIp}{!s.supportsProxies && ' · обновите агент'}</option>)}
      </Select>
      <Input label="Порт TCP" id="port" type="number" required min={1024} max={65535} value={port} onChange={e => { setPort(e.target.value); create.reset() }}/>
      <Firewall auto={autoFirewall} change={setAutoFirewall}/>
      <div className="grid grid-cols-2 gap-3">
        <Input label="Срок, дней" id="days" type="number" name="days" min="0" max="3650" defaultValue="0"/>
        <Input label="Трафик, ГиБ" id="limit" type="number" name="limit" min="0" max="1000000" defaultValue="0"/>
      </div>
      <p>0 — без ограничения. Лимит общий для всех устройств.</p>
      {create.error && <p role="alert" className="text-danger">{create.error.message}</p>}
      {suggestion && <Button type="button" variant="outline" onClick={() => { setPort(String(suggestion)); create.reset() }}>Выбрать порт {suggestion}</Button>}
      <Button type="submit" disabled={!node?.supportsProxies || create.isPending}>Создать прокси</Button>
    </form>
  </Dialog>
}

function Access({ id, close }: { id: number, close: () => void }) {
  const { data: p, error } = useQuery({ queryKey: ['proxy-access', id], queryFn: () => getAccess(id), gcTime: 0, retry: false })
  const [status, setStatus] = useState('')
  const copy = (value: string) => copyToClipboard(value).then(() => setStatus('Скопировано'), () => setStatus('Не удалось скопировать'))
  const telegram = p?.kind === 'mtproto'
  const link = p && telegram ? 'https://t.me/proxy?' + new URLSearchParams({ server: p.host, port: String(p.port), secret: p.secret }) : ''
  return <Dialog open title="Подключение" description={p?.name} onClose={close} className="max-h-[90dvh] overflow-y-auto">
    {error ? <p role="alert">{error.message}</p> : !p ? <p>Загрузка…</p> : <div className="grid gap-4 text-sm">
      {telegram ? <>
        <QRCodeSVG className="mx-auto bg-white p-3 rounded-xl w-full max-w-[280px] h-auto" size={280} value={link} marginSize={4}/>
        <p>Отсканируйте код камерой телефона или отправьте ссылку. В Telegram подтвердите подключение.</p>
        <Button onClick={() => copy(link)}>Скопировать ссылку Telegram</Button>
      </> : <>
        <Warning kind={p.kind}/>
        <p>Выберите {protocols[p.kind]} в настройках приложения. Нажмите на значение, чтобы скопировать его.</p>
        {Object.entries({ Сервер: p.host, Порт: String(p.port), Логин: p.login, Пароль: p.secret }).map(([name, value]) =>
          <button key={name} className="text-left rounded-lg px-3 py-2 bg-white/5 hover:bg-white/10" onClick={() => copy(value)}>
            <span className="block text-sub">{name}</span><code className="break-all">{value}</code>
          </button>)}
      </>}
      <p role="status" className="text-success">{status}</p>
      <p className="text-sub">Передавайте доступ только доверенным людям.</p>
    </div>}
  </Dialog>
}
