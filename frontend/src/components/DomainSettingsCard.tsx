import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, Globe, Network } from 'lucide-react'
import { enableNodeTLS, getCertificateDNS, getDomains, issueServerACME, type DomainSettings } from '@/api/servers'
import { CertificateDNSFields } from './CertificateDNSFields'
import { Button } from './ui/button'
import { Input } from './ui/input'

function DomainForm({ settings, nodes }: { settings: DomainSettings; nodes: boolean }) {
  const qc = useQueryClient()
  const id = nodes ? 'nodes' : settings.mainId
  const [draft, setDraft] = useState<string>()
  const fixed = nodes ? !!settings.zone : !settings.main || settings.main.managedTls || settings.main.state === 'issuing'
  const suggested = nodes ? settings.zone || settings.suggested : settings.domain
  const value = fixed ? suggested : draft ?? suggested
  const name = value.trim().toLowerCase().replace(/\.$/, '')
  const domain = nodes ? name.replace(/^\*\./, '') : name
  const dns = useMutation({ mutationFn: (host: string) => getCertificateDNS(id, host) })
  const current = dns.variables === domain
  const save = useMutation({
    mutationFn: async () => {
      if (nodes) return enableNodeTLS(domain)
      const main = await issueServerACME(settings.mainId, domain)
      return { ...settings, domain, main }
    },
    onSuccess: data => {
      qc.setQueryData(['domains'], data)
      void qc.invalidateQueries({ queryKey: ['domains'] })
      void qc.invalidateQueries({ queryKey: ['server-acme'] })
    },
  })
  return (
    <div className="space-y-3 pb-5 text-[13px] leading-relaxed text-sub">
      <p>{nodes
        ? 'Для всех текущих и будущих входных узлов нужна одна DNS-запись. Каждый узел получит отдельное имя и будет сам продлевать сертификат Let’s Encrypt.'
        : 'Для проверки достаточно домена Main. После выпуска панель сохранит его как имя сервера TLS (SNI).'}</p>
      {!fixed && <Input label={nodes ? 'Поддомен для узлов' : 'Домен Main'} id={nodes ? 'zone-name' : 'main-name'}
        value={value} disabled={save.isPending} placeholder={nodes ? 'vpn.example.com' : 'panel.example.com'}
        tooltip={nodes ? 'Подойдёт имя со звёздочкой или без неё. После включения поддомен закрепится за узлами.' : 'Укажи полное доменное имя, которое ведёт на Main.'}
        onChange={e => { setDraft(e.target.value); dns.reset(); save.reset() }} />}
      {!nodes && settings.main?.certExpiry && <p>Сертификат действует до {new Date(settings.main.certExpiry).toLocaleDateString('ru-RU')} · {settings.main.certIssuer}</p>}
      {!nodes && settings.main?.error && <p role="alert" className="text-danger">{settings.main.error}</p>}
      <CertificateDNSFields id={id} domain={domain} wildcard={nodes}
        result={current ? dns.data : undefined} pending={current && dns.isPending}
        error={current ? dns.error?.message : undefined} check={() => dns.mutate(domain)} />
      {!fixed && <>
        <p>{nodes && 'Перед первым выпуском обнови панели на узлах. '}При смене сертификата Hysteria перезапустится. Обнови подписки и замени одиночные ссылки со старым отпечатком.</p>
        <Button type="button" size="sm" loading={save.isPending} disabled={!current || !dns.data?.ok}
          onClick={() => {
            if (!nodes || window.confirm(`Закрепить *.${domain} за всеми входными узлами и включить автоматический выпуск?`)) save.mutate()
          }}>{nodes ? 'Включить автовыпуск для узлов' : 'Выпустить сертификат Main'}</Button>
        <p>Включая выпуск, ты принимаешь <a href="https://letsencrypt.org/repository/" target="_blank" rel="noreferrer" className="underline">условия Let’s Encrypt</a>.</p>
      </>}
      {save.error && <p role="alert" className="text-danger">{save.error.message}</p>}
    </div>
  )
}

export function DomainSettingsCard() {
  const { hash } = useLocation()
  const navigate = useNavigate()
  const open = hash.slice(1)
  const { data, error } = useQuery({
    queryKey: ['domains'], queryFn: getDomains,
    refetchInterval: q => q.state.data?.main?.state === 'issuing' ? 3000 : 60000,
  })
  const loaded = !!data
  useEffect(() => {
    if (loaded && (hash === '#node-domains' || hash === '#main-domain')) {
      document.getElementById('domains')?.scrollIntoView({ block: 'start' })
    }
  }, [hash, loaded])
  const main = data?.main
  const qc = useQueryClient()
  useEffect(() => {
    if (main?.state !== 'active') return
    for (const key of ['node-config', 'server-acme', 'subscriptions', 'user-connection']) {
      void qc.invalidateQueries({ queryKey: [key] })
    }
  }, [main?.state, main?.domain, qc])
  const status = !main ? 'Внешняя настройка' : main.error || main.state === 'error' ? 'Ошибка' : main.state === 'issuing' ? 'Выпуск…'
    : main.state === 'active' ? 'Автопродление' : main.managedTls ? 'Внешний сертификат' : 'Настроить'
  return (
    <section id="domains" className="surface scroll-mt-20 px-5 pt-5">
      <h2 className="pb-4 border-b border-line font-semibold text-[17px] tracking-tight">Домены, DNS и сертификаты</h2>
      {!data && <p className="pb-5 text-sm text-sub">{error?.message ?? 'Загружаем настройки…'}</p>}
      {data && [false, true].map(nodes => {
        const id = nodes ? 'node-domains' : 'main-domain'
        const Icon = nodes ? Network : Globe
        const zone = data.zone || data.suggested
        return <div key={id} className="border-b border-line last:border-0">
          <button type="button" className="grid grid-cols-[auto_1fr_auto] sm:grid-cols-[auto_1fr_auto_auto] w-full items-center gap-x-3 gap-y-1 py-5 text-left text-sm group"
            aria-expanded={open === id} onClick={() => navigate({ hash: open === id ? '' : id }, { replace: true })}>
            <Icon size={18} className="shrink-0 text-sub" />
            <span className="min-w-0 text-text group-hover:text-accent font-medium">{nodes ? 'Входные узлы' : 'Главная панель'}
              <span className="mt-1 block break-all font-normal text-[13px] text-sub">{nodes ? zone ? '*.' + zone : 'Выбрать поддомен' : data.domain || 'Указать домен'}</span>
            </span>
            <span className="col-start-3 sm:hidden row-start-1"><ChevronDown size={16} className={open === id ? 'rotate-180' : ''}/></span>
            <span className="col-start-2 text-[13px] sm:col-auto"><span className={nodes ? data.zone ? 'text-success' : 'text-accent' : main?.error || main?.state === 'error' ? 'text-danger' : main?.state === 'active' ? 'text-success' : 'text-accent'}>
              {nodes ? data.zone ? 'Автовыпуск включён' : 'Настроить' : status}
            </span></span>
            <ChevronDown size={16} className={open === id ? 'hidden sm:block rotate-180 text-sub' : 'hidden sm:block text-sub'} />
          </button>
          {open === id && <DomainForm settings={data} nodes={nodes} />}
        </div>
      })}
    </section>
  )
}
