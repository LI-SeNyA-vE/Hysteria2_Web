import { Input } from '@/components/ui/input'
import type { HysteriaQUIC, HysteriaTransport } from '@/types'

type NumberField = 'initStreamReceiveWindow' | 'maxStreamReceiveWindow' | 'initConnReceiveWindow' | 'maxConnReceiveWindow' | 'maxIncomingStreams'

const quicNumbers: { field: NumberField; label: string; placeholder: string; hint: string }[] = [
  { field: 'initStreamReceiveWindow', label: 'Начальное окно потока, байт', placeholder: '8388608', hint: 'Сколько данных один поток может принять до подтверждения.' },
  { field: 'maxStreamReceiveWindow', label: 'Максимальное окно потока, байт', placeholder: '8388608', hint: 'Предел для одного потока. Большее окно может увеличить расход памяти.' },
  { field: 'initConnReceiveWindow', label: 'Начальное окно соединения, байт', placeholder: '20971520', hint: 'Общее окно для потоков одного клиента.' },
  { field: 'maxConnReceiveWindow', label: 'Максимальное окно соединения, байт', placeholder: '20971520', hint: 'Предел для всего подключения. Имеет значение на быстрых каналах с высокой задержкой.' },
  { field: 'maxIncomingStreams', label: 'Одновременные входящие потоки', placeholder: '1024', hint: 'Если лимит низкий, параллельные загрузки могут ждать свободный поток.' },
]

interface Props {
  section: 'speed' | 'udp' | 'quic'
  value: HysteriaTransport
  onChange: (value: HysteriaTransport) => void
  hasBandwidthLimit: boolean
}

export function HysteriaTransportFields({ section, value, onChange, hasBandwidthLimit }: Props) {
  function update(patch: Partial<HysteriaTransport>) {
    onChange({ ...value, ...patch })
  }

  function updateQUIC(patch: Partial<HysteriaQUIC>) {
    const quic = { ...value.quic, ...patch }
    update({ quic: Object.values(quic).some(Boolean) ? quic : undefined })
  }

  if (section === 'speed') {
    return (
      <div className="space-y-4">
        <label className="block space-y-2 text-[13px] text-sub">
          <span>Управление перегрузкой</span>
          <select className="w-full rounded-xl bg-[#25252d] p-3" value={value.congestion?.type ?? ''}
            onChange={e => {
              const type = e.target.value
              update({ congestion: type === 'bbr' || type === 'reno' ? { type } : undefined })
            }}>
            <option value="">По умолчанию (BBR)</option>
            <option value="bbr">BBR</option>
            <option value="reno">Reno</option>
          </select>
          <span className="block text-[12px] text-dim">Определяет, как сервер подбирает темп отправки, когда не используется Brutal.</span>
        </label>
        {value.congestion?.type === 'bbr' && (
          <label className="block space-y-2 text-[13px] text-sub">
            <span>Профиль BBR</span>
            <select className="w-full rounded-xl bg-[#25252d] p-3" value={value.congestion.bbrProfile ?? 'standard'}
              onChange={e => update({ congestion: { type: 'bbr', bbrProfile: e.target.value as 'standard' | 'conservative' | 'aggressive' } })}>
              <option value="standard">Стандартный</option>
              <option value="conservative">Консервативный</option>
              <option value="aggressive">Агрессивный</option>
            </select>
            <span className="block text-[12px] text-dim">Агрессивный профиль может поднять скорость, но увеличивать задержку под нагрузкой.</span>
          </label>
        )}
        <Toggle label="Игнорировать полосу клиента" checked={!!value.ignoreClientBandwidth}
          disabled={hasBandwidthLimit && !value.ignoreClientBandwidth}
          hint={hasBandwidthLimit ? 'Сначала убери лимиты полосы выше. Без Brutal они не действуют.' : 'Отключает согласование Brutal. Клиент и сервер используют свои алгоритмы.'}
          onChange={checked => update({ ignoreClientBandwidth: checked, ...(checked ? { disableLossCompensation: false } : {}) })} />
        <Toggle label="Без компенсации потерь Brutal" checked={!!value.disableLossCompensation}
          disabled={!!value.ignoreClientBandwidth}
          hint="Сервер не увеличивает темп отправки сверх целевой скорости для компенсации потерь. Действует только на отправку с Brutal."
          onChange={checked => update({ disableLossCompensation: checked })} />
        <Toggle label="Встроенный тест скорости Hysteria" checked={!!value.speedTest}
          hint="Разрешает совместимому клиенту замерить участок до сервера. Это отдельный тест от спидтеста Hiddify."
          onChange={checked => update({ speedTest: checked })} />
      </div>
    )
  }
  if (section === 'udp') {
    return (
      <div className="space-y-4">
        <Toggle label="Запретить UDP внутри туннеля" checked={!!value.disableUDP}
          hint="Может затронуть игры, звонки и DNS. Само соединение Hysteria по-прежнему использует UDP."
          onChange={checked => update({ disableUDP: checked, ...(checked ? { udpIdleTimeout: undefined } : {}) })} />
        {!value.disableUDP && (
          <Input id="udp-idle-timeout" label="Таймаут UDP без активности" placeholder="60s" value={value.udpIdleTimeout ?? ''}
            hint="Сколько держать UDP-сессию без пакетов. Пустое поле оставляет значение Hysteria по умолчанию."
            onChange={e => update({ udpIdleTimeout: e.target.value.trim() || undefined })} />
        )}
      </div>
    )
  }
  return (
    <div className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-2">
              {quicNumbers.map(({ field, label, placeholder, hint }) => (
                <Input key={field} id={`quic-${field}`} label={label} type="number" min={1} step={1} placeholder={placeholder}
                  hint={hint} value={value.quic?.[field] ?? ''}
                  onChange={e => updateQUIC({ [field]: e.target.value === '' ? undefined : e.target.valueAsNumber })} />
              ))}
              <Input id="quic-idle-timeout" label="Таймаут простоя QUIC" placeholder="30s" value={value.quic?.maxIdleTimeout ?? ''}
                hint="Когда считать подключение потерянным, если по нему нет активности."
                onChange={e => updateQUIC({ maxIdleTimeout: e.target.value.trim() || undefined })} />
            </div>
            <Toggle label="Отключить определение MTU" checked={!!value.quic?.disablePathMTUDiscovery}
              hint="Уместно при диагностике проблем с крупными пакетами. Может снизить скорость."
              onChange={checked => updateQUIC({ disablePathMTUDiscovery: checked })} />
            <Toggle label="Отключить stateless reset" checked={!!value.quic?.disableStatelessReset}
              hint="Клиент может дольше ждать переподключения после перезапуска сервера."
              onChange={checked => updateQUIC({ disableStatelessReset: checked })} />
    </div>
  )
}

function Toggle({ label, hint, checked, onChange, disabled }: {
  label: string
  hint: string
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}) {
  return (
    <label className="group flex items-start justify-between gap-5 rounded-xl border border-white/10 bg-white/[0.025] px-4 py-3.5 text-[13px] text-sub has-[:disabled]:opacity-70">
      <span className="font-medium text-text">{label}<span className="mt-1 block max-w-prose text-[12px] font-normal leading-relaxed text-dim">{hint}</span></span>
      <span className="relative mt-0.5 shrink-0">
        <input type="checkbox" role="switch" aria-label={label} className="peer sr-only" checked={checked} disabled={disabled}
          onChange={e => onChange(e.target.checked)} />
        <span aria-hidden="true" className="relative block h-6 w-11 rounded-full border border-white/15 bg-white/10 transition-colors after:absolute after:start-1 after:top-[3px] after:h-4 after:w-4 after:rounded-full after:bg-white after:transition-transform peer-checked:bg-accent peer-checked:after:translate-x-5 peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-accent peer-disabled:opacity-50" />
      </span>
    </label>
  )
}
