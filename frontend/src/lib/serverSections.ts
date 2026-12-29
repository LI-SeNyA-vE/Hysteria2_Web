import { Gauge, LockKeyhole, Network, Radio, SlidersHorizontal } from 'lucide-react'

export const HYSTERIA_SECTIONS = [
  { id: 'connection', label: 'Подключение', icon: Network, description: 'Порт сервера и параметры, которые попадут в ссылки подключения.' },
  { id: 'speed', label: 'Скорость', icon: Gauge, description: 'Лимиты полосы, управление перегрузкой и встроенный спидтест.' },
  { id: 'udp', label: 'UDP', icon: Radio, description: 'Переадресация UDP-трафика приложений внутри туннеля.' },
  { id: 'quic', label: 'QUIC', icon: SlidersHorizontal, description: 'Для обычной работы оставь поля пустыми, а переключатели выключенными. Hysteria применит штатные значения, указанные в полях.' },
  { id: 'service', label: 'Служба и TLS', icon: LockKeyhole, description: 'Состояние Hysteria2 и отпечаток сертификата этого сервера.' },
] as const

export type HysteriaSection = typeof HYSTERIA_SECTIONS[number]['id']
