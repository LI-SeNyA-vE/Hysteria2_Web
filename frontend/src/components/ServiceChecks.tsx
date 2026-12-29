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
  if (network === 'none') return <span className="text-danger">Нет ответов</span>
  if (checks.restricted) return <span className="text-warning">Есть ограничения</span>
  if (network === 'partial') return <span className="text-warning">Есть сбои</span>
  if (!checks.region) return <span className="text-sub">Страна неизвестна</span>
  return <span className="text-sub">{network === 'all' ? route ? 'Сервисы отвечают' : 'Сеть отвечает' : 'Неполные данные'}</span>
}

export function ServiceChecks({ checks }: { checks: ServiceReadings }) {
  if (!checks) return <p className="text-[13px] text-sub">Свежих замеров нет. Обновите статусы и дождитесь синхронизации.</p>
  const { region, summary, telegramOnly } = checks
  const support = [
    ['ChatGPT', 'ChatGPT', region?.chatgpt],
    ['Gemini', 'Gemini', region?.gemini],
    ['YouTube Premium', 'YouTube', region?.youtubePremium],
  ] as const
  return <div className="@container space-y-3 text-[13px] text-sub tabular-nums">
    <div className="flex items-center flex-wrap gap-1 justify-between">
      <h4 className="font-medium text-text">{telegramOnly ? 'Связь с Telegram' : 'Время ответа по сети'}</h4>
      <time className="text-xs" dateTime={checks.checkedAt}>Проверено в {new Date(checks.checkedAt).toLocaleTimeString('ru')}</time>
    </div>
    <dl className={telegramOnly ? '' : 'grid grid-cols-2 @[21rem]:grid-cols-3 @[48rem]:grid-cols-6 gap-2 [overflow-wrap:anywhere]'}>
      {summary.map(([name, value]) => <div key={name} className={telegramOnly ? 'flex items-center gap-2' : 'rounded-lg bg-elevated py-2.5 px-3'}>
        <dt>{name}</dt>
        <dd className="font-semibold"><ResponseTime value={value} telegram={name === 'Telegram' && checks.telegramComplete}/></dd>
      </div>)}
    </dl>
    {!telegramOnly && <>
      <dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        {checks.russian.map(([name, value]) => <div key={name} className="flex gap-1.5">
          <dt>{name}</dt><dd><ResponseTime value={value}/></dd>
        </div>)}
      </dl>
      <div className="border-t border-line pt-3">
        <h4 className="font-medium text-text">Поддержка страны выхода · {region?.country ?? 'страна неизвестна'}</h4>
        <dl className="mt-2 grid gap-2 @[37rem]:grid-cols-3">
          {support.map(([name, site, listed]) => {
            const refused = summary.some(([key, value]) => key === site && value === 'region')
            return <div key={name} className="flex justify-between gap-1 flex-wrap @[37rem]:block">
              <dt>{name}</dt>
              <dd className={refused || listed === false ? 'text-warning' : listed ? 'text-success' : 'text-sub'}>
                {refused ? 'Отказ по региону' : listed === undefined ? 'Нет данных' : listed ? 'Поддерживается' : 'Не поддерживается'}
              </dd>
            </div>
          })}
        </dl>
      </div>
      <p className="text-xs">Ответ сайта не подтверждает вход в аккаунт, оплату или доступ к функциям.</p>
    </>}
    <details className="text-xs leading-relaxed">
      <summary className="text-accent font-medium">Как проходит проверка</summary>
      <p className="mt-1">Замер каждые две минуты от входного сервера через выбранный выход, без пути от устройства.</p>
      {telegramOnly ? <p>MTProto работает только с Telegram. Проверка маршрута не использует ваш ключ.</p> :
        <p>RU — среднее двух сайтов. Страну выхода по Cloudflare сверяем со списками для ChatGPT, веб-версии Gemini для личных аккаунтов и оформления YouTube Premium. Сервисы могут определить регион иначе. Для YouTube замеряем связь с сайтом, без проверки воспроизведения видео.</p>}
    </details>
  </div>
}
