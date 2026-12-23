import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { getNodeConfig, saveNodeConfig } from '@/api/servers'
import { getHysteriaStatus, installHysteria, reloadConfig, regenerateCert, startHysteria, stopHysteria } from '@/api/hysteria'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { copyToClipboard } from '@/lib/utils'
import type { HysteriaConfig, Server } from '@/types'

export function ServerHysteriaSettings({ server }: { server: Server }) {
  const qc = useQueryClient()
  const local = server.role === 'main_node1'
  const configKey = ['node-config', server.id]
  const config = useQuery({ queryKey: configKey, queryFn: () => getNodeConfig(server.id) })
  const status = useQuery({
    queryKey: ['hysteria-status'],
    queryFn: getHysteriaStatus,
    enabled: local,
    refetchInterval: 5_000,
  })
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: configKey })
    void qc.invalidateQueries({ queryKey: ['servers'] })
    void qc.invalidateQueries({ queryKey: ['hysteria-status'] })
  }
  const action = useMutation({
    mutationFn: async (operation: 'install' | 'start' | 'stop' | 'reload' | 'cert') => {
      if (operation === 'cert') {
        await regenerateCert()
      } else {
        const operations = { install: installHysteria, start: startHysteria, stop: stopHysteria, reload: reloadConfig }
        await operations[operation]()
      }
    },
    onSuccess: refresh,
  })
  const pin = config.data?.certSha256
  const [copied, setCopied] = useState(false)

  return (
    <div className="space-y-4">
      {local && status.data && (
        <Card>
          <CardHeader><CardTitle>Служба Hysteria2</CardTitle></CardHeader>
          <CardContent className="space-y-3">
            <p className="text-[13px] text-sub">
              {status.data.running ? 'Работает' : status.data.installed ? 'Остановлена' : 'Не установлена'}
              {status.data.version && ` · ${status.data.version}`}
            </p>
            <div className="flex flex-wrap gap-2">
              {!status.data.installed ? (
                <Button size="sm" disabled={action.isPending} onClick={() => action.mutate('install')}>Установить</Button>
              ) : (
                <>
                  <Button size="sm" disabled={action.isPending} onClick={() => action.mutate(status.data.running ? 'stop' : 'start')}>
                    {status.data.running ? 'Стоп' : 'Запустить'}
                  </Button>
                  {status.data.running && <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => action.mutate('reload')}>Перезагрузить</Button>}
                </>
              )}
            </div>
          </CardContent>
        </Card>
      )}
      <p className="text-[12px] text-dim">Настройки действуют на этот сервер и применяются при следующей синхронизации, когда сервер в сети.</p>
      {config.isPending && <p className="text-[13px] text-dim">Загружаем настройки…</p>}
      {config.isError && <p role="alert" className="text-[13px] text-danger">{config.error.message}</p>}
      {config.data && <ConfigSection serverId={server.id} config={config.data} onSaved={refresh} />}
      {config.data && (
        <Card>
          <CardHeader><CardTitle>Сертификат TLS</CardTitle></CardHeader>
          <CardContent className="space-y-3">
            <p className="text-[12px] text-dim">Отпечаток позволяет совместимому клиенту проверить сертификат этого сервера.</p>
            <div className="flex gap-2">
              <Input value={pin || ''} placeholder="Отпечаток пока отсутствует" readOnly className="font-mono text-[12px]" />
              {pin && <Button aria-label="Скопировать отпечаток" variant="outline" size="icon" className="shrink-0"
                onClick={async () => { await copyToClipboard(pin); setCopied(true); setTimeout(() => setCopied(false), 2000) }}>
                {copied ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
              </Button>}
            </div>
            {local && (
              <Button size="sm" variant="outline" disabled={action.isPending} onClick={() => {
                if (window.confirm('После смены сертификата клиентам с прежним отпечатком понадобится новая ссылка. Продолжить?')) action.mutate('cert')
              }}>Перегенерировать</Button>
            )}
          </CardContent>
        </Card>
      )}
      {(status.isError || action.isError) && (
        <p role="alert" className="text-[12px] text-danger">{action.error?.message ?? status.error?.message}</p>
      )}
    </div>
  )
}

function ConfigSection({ serverId, config, onSaved }: { serverId: number; config: HysteriaConfig; onSaved: () => void }) {
  const [port, setPort]     = useState(String(config.port))
  const [obfs, setObfs]     = useState(config.obfsPassword)
  const [mask, setMask]     = useState(config.masqueradeUrl)
  const [bwUp, setBwUp]     = useState(config.bandwidthUp)
  const [bwDown, setBwDown] = useState(config.bandwidthDown)
  const [sni, setSni]       = useState(config.sni)
  const [saved, setSaved]   = useState(false)

  const saveMut = useMutation({
    mutationFn: () => saveNodeConfig(serverId, {
      port: Number(port),
      obfsPassword: obfs,
      masqueradeUrl: mask,
      bandwidthUp: bwUp,
      bandwidthDown: bwDown,
      sni,
    }),
    onSuccess: () => { onSaved(); setSaved(true); setTimeout(() => setSaved(false), 2000) },
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>Конфигурация</CardTitle>
      </CardHeader>
      <CardContent>
        <div className="space-y-4">
          <Input
            label="UDP порт"
            type="number"
            min="1"
            max="65535"
            value={port}
            onChange={e => setPort(e.target.value)}
            hint="Убедись, что новый UDP-порт открыт на сервере и у хостинга"
          />
          <Input
            label="Пароль Salamander"
            type="password"
            value={obfs}
            onChange={e => setObfs(e.target.value)}
            hint="Должен совпадать у сервера и клиента. Пустое поле отключает Salamander."
          />
          <Input
            label="URL фонового сайта"
            placeholder="https://news.ycombinator.com"
            value={mask}
            onChange={e => setMask(e.target.value)}
            hint="Обычный веб-ответ. Пустое поле отключает фоновый сайт."
          />
          <Input
            label="SNI (подставляется в ссылку клиента)"
            placeholder="vpn.example.com"
            value={sni}
            onChange={e => setSni(e.target.value)}
            hint="Пусто = без SNI в URI"
          />
          <div className="grid gap-3 sm:grid-cols-2">
            <Input
              label="Лимит Upload (сервер→клиент)"
              placeholder="напр. 100 mbps"
              value={bwUp}
              onChange={e => setBwUp(e.target.value)}
              hint="Пусто = без лимита"
            />
            <Input
              label="Лимит Download (клиент→сервер)"
              placeholder="напр. 1 gbps"
              value={bwDown}
              onChange={e => setBwDown(e.target.value)}
              hint="Пусто = без лимита"
            />
          </div>
          <p className="text-[12px] text-dim">После смены порта, пароля Salamander или SNI импортируй новую ссылку подключения.</p>
          {saveMut.isError && <p role="alert" className="text-[12px] text-danger">{saveMut.error.message}</p>}
          <Button size="sm" disabled={!port || !Number.isInteger(Number(port)) || Number(port) < 1 || Number(port) > 65535} loading={saveMut.isPending} onClick={() => saveMut.mutate()}>
            {saved ? <><Check className="w-3.5 h-3.5" /> Сохранено</> : 'Сохранить'}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
