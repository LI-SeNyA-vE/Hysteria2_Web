import { serviceAvailability, type Reading, type ServiceReadings } from '@/lib/proxyServices'

function ResponseTime({ value }: { value: Reading }) {
  if (value === undefined) return <span className="text-sub">Нет данных</span>
  if (value === 'partial') return <span className="text-warning">1 из 2</span>
  if (typeof value === 'object') {
    const count = value.availableDCs
    return <span className={count === 5 ? 'text-success' : count === 0 ? 'text-danger' : 'text-warning'}>
      <span aria-hidden="true">{count}/5 ДЦ</span>
      <span className="sr-only">Дата-центров с ответом {count} из 5</span>
    </span>
  }
  if (value === 0) return <span className="text-danger">Нет ответа</span>
  return <span className="text-success">{value} мс</span>
}

export function ServiceSummary({ checks }: { checks: ServiceReadings }) {
  if (!checks) return <span className="text-sub">Нет данных</span>
  if (checks.telegramOnly) {
    const [label, value] = checks.summary[0]
    return <span>{label} <ResponseTime value={value}/></span>
  }
  switch (serviceAvailability(checks)) {
    case 'all': return <span className="text-success">Все доступны</span>
    case 'partial': return <span className="text-warning">Частичный доступ</span>
    case 'none': return <span className="text-danger">Нет ответов</span>
    default: return <span className="text-sub">Неполные данные</span>
  }
}

export function ServiceChecks({ checks }: { checks: ServiceReadings }) {
  if (!checks) return <p className="text-[13px] text-sub">Свежих замеров нет. Обновите статусы и дождитесь синхронизации.</p>
  return <div className="@container space-y-3 text-[13px] text-sub tabular-nums">
    <dl className={checks.telegramOnly ? '' : 'grid grid-cols-2 @[21rem]:grid-cols-3 @[43rem]:grid-cols-6 gap-2'}>
      {checks.summary.map(([name, value]) => (
        <div key={name} className={checks.telegramOnly ? 'flex items-center gap-2' : 'rounded-lg bg-white/[.04] py-2 px-3'}>
          <dt className="text-text">{name}</dt>
          <dd className="font-medium"><ResponseTime value={value}/></dd>
        </div>
      ))}
    </dl>
    {!!checks.russian.length && <dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
      {checks.russian.map(([name, value]) => <div key={name} className="flex gap-1.5">
        <dt>{name}</dt><dd><ResponseTime value={value}/></dd>
      </div>)}
    </dl>}
    {checks.dataCenters.length === 5 && <div>
      <p className="text-xs mb-1.5">Дата-центры Telegram</p>
      <dl className="grid gap-1.5 grid-cols-2 @[16rem]:grid-cols-3 @[24rem]:grid-cols-5 text-xs">
        {checks.dataCenters.map(([name, value]) => (
          <div className="border-l-2 border-white/10 pl-2" key={name}>
            <dt className="text-text">{name}</dt><dd><ResponseTime value={value}/></dd>
          </div>
        ))}
      </dl>
    </div>}
    <div className="border-t border-white/[.08] pt-3 space-y-1 text-xs leading-relaxed">
      <p>Проверено в <time dateTime={checks.checkedAt}>{new Date(checks.checkedAt).toLocaleTimeString('ru')}</time> · каждые 2 мин</p>
      <p>Время ответа от входного сервера через выбранный выход. Путь от устройства до входа не учитывается.</p>
      {checks.telegramOnly
        ? <p>MTProto работает только с Telegram. Проверка маршрута не использует ваш ключ.</p>
        : <p>RU — среднее время ответа двух сайтов. Доступность страниц не гарантирует вход в аккаунт, генерацию ответов или воспроизведение видео.</p>}
    </div>
  </div>
}
