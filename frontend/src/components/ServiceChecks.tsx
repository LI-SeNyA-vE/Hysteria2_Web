import { serviceAvailability, webIssueLabels, type Reading, type ServiceReadings } from '@/lib/proxyServices'

function ResponseTime({ value, telegram = false }: { value: Reading, telegram?: boolean }) {
  if (value === undefined) return <span className="text-sub">Нет данных</span>
  if (value === 'partial') return <span className="text-warning">Есть сбои</span>
  if (typeof value === 'string') return <span className="text-warning">{webIssueLabels[value]}</span>
  if (value === 0) return <span className="text-danger">Нет ответа</span>
  return <span className={telegram ? 'text-success' : 'text-text'} title={telegram ? 'Типичное время ответа Telegram по маршруту' : undefined}>{value} мс</span>
}

export function ServiceSummary({ checks, route = false }: { checks: ServiceReadings, route?: boolean }) {
  if (!checks) return <span className="text-sub">Нет данных</span>
  if (checks.telegramOnly) {
    const [label, value] = checks.summary[0]
    return <span>{label} · <ResponseTime value={value} telegram={checks.telegramComplete}/></span>
  }
  const network = serviceAvailability(checks)
  if (!route && network === 'none') return <span className="text-danger">Нет ответов</span>
  if (checks.restricted) return <span className="text-warning">Есть ограничения</span>
  if (network === 'partial') return <span className="text-warning">Есть сбои</span>
  if (!checks.region) return <span className="text-sub">Страна неизвестна</span>
  if (route) return <span>Сервисы</span>
  return <span className="text-sub">{network === 'all' ? 'Сеть отвечает' : 'Неполные данные'}</span>
}

function CountrySupport({ name, value, region }: {
  name: string, value: Reading, region: NonNullable<ServiceReadings>['region'],
}) {
  // An explicit regional refusal from the site takes precedence over its country list.
  if (!region || value === 'region') return null
  const listed = name === 'YouTube' ? region.youtubePremium
    : name === 'ChatGPT' ? region.chatgpt : name === 'Gemini' ? region.gemini : undefined
  if (listed === undefined) return null
  return <dd className={`mt-1 text-xs ${listed ? 'text-sub' : 'text-warning font-medium'}`}>
    {name === 'YouTube' && 'Premium · '}{region.country} {listed ? 'поддерживается' : 'не поддерживается'}
  </dd>
}

export function ServiceChecks({ checks }: { checks: ServiceReadings }) {
  if (!checks) return <p className="text-[13px] text-sub">Свежих замеров нет. Обновите статусы и дождитесь синхронизации.</p>
  return <div className="@container space-y-3 text-[13px] text-sub tabular-nums">
    {!checks.telegramOnly && <p className="text-xs">
      Время ответа по сети · {checks.region ? <>Страна выхода <span className="text-text">{checks.region.country}</span></> : 'Страна выхода неизвестна'}
    </p>}
    <dl className={checks.telegramOnly ? '' : 'grid grid-cols-2 @[21rem]:grid-cols-3 @[49rem]:grid-cols-6 gap-2 [overflow-wrap:anywhere]'}>
      {checks.summary.map(([name, value]) => (
        <div key={name} className={checks.telegramOnly ? 'flex items-center gap-2' : 'rounded-lg bg-white/[.04] py-2 px-3'}>
          <dt className="text-text">{name}</dt>
          <dd className="font-medium"><ResponseTime value={value} telegram={name === 'Telegram' && checks.telegramComplete}/></dd>
          <CountrySupport name={name} value={value} region={checks.region}/>
        </div>
      ))}
    </dl>
    {!!checks.russian.length && <dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
      {checks.russian.map(([name, value]) => <div key={name} className="flex gap-1.5">
        <dt>{name}</dt><dd><ResponseTime value={value}/></dd>
      </div>)}
    </dl>}
    <div className="border-t border-white/[.08] pt-3 space-y-1 text-xs leading-relaxed">
      <p>Проверено в <time dateTime={checks.checkedAt}>{new Date(checks.checkedAt).toLocaleTimeString('ru')}</time> · каждые 2 мин</p>
      <p>Замер от входного сервера через выбранный выход, без пути от устройства.</p>
      {checks.telegramOnly
        ? <p>MTProto работает только с Telegram. Проверка маршрута не использует ваш ключ.</p>
        : <>
          <p>RU — среднее двух сайтов. Для YouTube замеряем только связь с сайтом.</p>
          <p>{checks.region
            ? 'Страну выхода по Cloudflare сверяем со списками стран для ChatGPT, веб-версии Gemini для личных аккаунтов и оформления YouTube Premium. Сервисы могут определить страну иначе.'
            : 'Без страны выхода поддержка ChatGPT, Gemini и YouTube Premium неизвестна.'}</p>
          <p>Вход в аккаунт, генерацию ответов, оплату подписки и просмотр видео не проверяем.</p>
        </>}
    </div>
  </div>
}
