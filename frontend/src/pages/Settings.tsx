import { useState, useEffect } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { PanelLink as Link } from '@/components/layout/PanelLink'
import { useLocation } from 'react-router-dom'
import { ArrowRight, Download, ExternalLink, KeyRound, RefreshCw, Upload } from 'lucide-react'
import { getServers, pushNodeUpdate } from '@/api/servers'
import { checkUpdate, applyUpdate, getPanelVersion } from '@/api/update'
import { isMain, serverLink, serverTitle } from '@/lib/network'
import { ChangePasswordDialog } from '@/components/ChangePasswordDialog'
import { DomainSettingsCard } from '@/components/DomainSettingsCard'
import { PageHeader } from '@/components/shared/PageHeader'
import { RefreshStatus } from '@/components/RefreshStatus'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'

export function Settings() {
  const { hash } = useLocation()
  const qc = useQueryClient()
  const [dialog, setDialog] = useState<'password' | 'panel' | 'agents'>()
  const nodes = useQuery({ queryKey: ['servers'], queryFn: getServers, refetchInterval: 10000 })
  const version = useQuery({ queryKey: ['panel-version'], queryFn: getPanelVersion })
  const update = useQuery({ queryKey: ['update-check'], queryFn: checkUpdate, staleTime: 3600000, retry: false })
  const save = useMutation({
    mutationFn: (kind: 'agents' | 'panel') => kind === 'agents' ? pushNodeUpdate() : applyUpdate(),
    onSuccess: (_, kind) => {
      setDialog(undefined)
      setTimeout(() => {
        for (const key of ['servers', 'panel-version', 'update-check']) void qc.invalidateQueries({ queryKey: [key] })
      }, kind === 'panel' ? 5000 : 15000)
    },
  })
  const main = nodes.data?.find(isMain)
  const agents = nodes.data?.filter(s => !isMain(s)) ?? []
  const current = version.data?.currentVersion || main?.panelVersion
  const info = update.data
  const different = agents.filter(s => s.panelVersion && current && s.panelVersion !== current)
  const unknown = agents.filter(s => !s.panelVersion).length
  useEffect(() => {
    if (hash === '#updates') document.getElementById('updates')?.scrollIntoView()
  }, [hash])
  const close = () => { if (!save.isPending) setDialog(undefined) }

  return <div className="page">
    <PageHeader title="Настройки панели" description="Домены, сертификаты и обновления для всей сети"
      action={<RefreshStatus sources={['domains', 'servers', 'panel-version', 'certificate-dns']}/>}/>
    <div className="grid gap-5 items-start xl:grid-cols-[minmax(0,1.65fr)_minmax(320px,1fr)]">
      <div className="min-w-0 space-y-5">
        <DomainSettingsCard/>
        <section id="updates" className="surface scroll-mt-20">
          <div className="section-heading border-b border-line"><h2>Обновления</h2>
            <Button size="sm" variant="outline" loading={update.isFetching} onClick={() => update.refetch()}>
              <RefreshCw size={14}/>{update.isError ? 'Повторить' : 'Проверить'}
            </Button>
          </div>
          <div className="px-5 divide-y divide-line text-sm">
            <div className="py-5 space-y-3">
              <h3 className="font-semibold">Панель на Main <span className="text-accent ml-1">{current}</span></h3>
              {update.isError ? <p role="alert" className="text-warning">{update.error.message}</p>
                : !info ? <p>Проверяем обновления…</p>
                : info.updateAvailable ? <div className="flex items-center flex-wrap gap-3">
                  <Button size="sm" disabled={save.isSuccess && save.variables === 'panel'} onClick={() => { save.reset(); setDialog('panel') }}>
                    <Download size={15}/>Обновить до {info.latestVersion}
                  </Button>
                  {info.releaseUrl && <a className="text-link" href={info.releaseUrl} target="_blank" rel="noreferrer">Что нового <ExternalLink size={14}/></a>}
                </div> : <p className="text-sub">{info.currentVersion === 'dev' ? 'Проверка версии недоступна' : 'Установлена актуальная версия панели'}</p>}
              {save.isSuccess && save.variables === 'panel' && <p role="status" className="text-success">Запрошено обновление до {save.data.version}. Дождитесь перезапуска панели.</p>}
            </div>
            <div className="py-5 space-y-3">
              <h3 className="font-semibold">Агенты на серверах</h3>
              {nodes.isError ? <p className="text-warning" role="alert">Нет свежих данных об агентах.</p>
                : nodes.isPending ? <p>Загружаем версии…</p> : !agents.length ? <p className="text-sub">Удалённых агентов нет</p> : <>
                  {different.length > 0 && <p className="text-warning">Версия отличается от панели у {different.length} из {agents.length}</p>}
                  {unknown > 0 && <p className="text-warning">Версия неизвестна у {unknown} из {agents.length}</p>}
                  {agents.map(s => <Link key={s.id} to={serverLink(s.id)} className="flex justify-between gap-3 text-sub hover:text-accent">
                    <span className="truncate">{serverTitle(s)}</span>
                    <span>{s.panelVersion || 'Нет данных'}</span>
                  </Link>)}
                  <Button variant="outline" size="sm" onClick={() => { save.reset(); setDialog('agents') }}><Upload size={15}/>Обновить агенты</Button>
                </>}
              {save.isSuccess && save.variables === 'agents' && <p role="status" className="text-success">Агенты получат {save.data.version} при следующей синхронизации.</p>}
            </div>
          </div>
        </section>
      </div>
      <div className="space-y-5 min-w-0">
        <section className="surface p-5 space-y-4 text-sm">
          <h2 className="font-semibold text-[17px] tracking-tight">Роль Main</h2>
          {main ? <>
            <p>{main.role === 'main_node1' ? 'Управляет сетью и принимает VPN-подключения.' : 'Управляет сетью. Подключения VPN принимают входные узлы.'}</p>
            <p className="text-sub break-all">{serverTitle(main)} · {main.publicIp}</p>
            <Link className="text-link" to={serverLink(main.id)}>Настройки сервера <ArrowRight size={14}/></Link>
            {main.role === 'main_node1' && <Link className="flex text-accent text-[13px] items-center gap-2 hover:underline" to={serverLink(main.id, 'service')}>Служба VPN и TLS <ArrowRight size={14}/></Link>}
          </> : <p className="text-sub">{nodes.isPending ? 'Загрузка…' : 'Данные Main недоступны'}</p>}
        </section>
        <section className="surface p-5">
          <h2 className="font-semibold text-[17px] mb-4 tracking-tight">Вход в панель</h2>
          <Button size="sm" variant="outline" onClick={() => setDialog('password')}><KeyRound size={15}/>Сменить пароль</Button>
        </section>
      </div>
    </div>
    {dialog === 'password' ? <ChangePasswordDialog onClose={close}/> : dialog &&
      <Dialog open title={dialog === 'agents' ? 'Обновить все агенты?' : 'Обновить панель?'} onClose={close}>
        <p className="text-sm text-sub">{dialog === 'agents' ? 'При синхронизации удалённые серверы получат версию панели. Возможен краткий перерыв связи.' : 'Панель перезапустится. Версии удалённых агентов сохранятся.'}</p>
        {save.error && <p className="notice text-danger" role="alert">{save.error.message}</p>}
        <div className="flex gap-2 justify-end mt-5"><Button variant="outline" disabled={save.isPending} onClick={close}>Отмена</Button>
          <Button loading={save.isPending} onClick={() => save.mutate(dialog)}>Обновить</Button></div>
      </Dialog>}
  </div>
}
