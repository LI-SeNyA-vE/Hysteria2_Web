import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { apiFetch } from '@/api/client'

export function RefreshStatus({ sources, probe = false }: { sources: string[], probe?: boolean | 'routes' }) {
  const client = useQueryClient()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(false)
  async function refresh() {
    setPending(true)
    setError(false)
    try {
      if (probe) await apiFetch<void>(probe === 'routes' ? '/vpn-routes/refresh' : '/proxies/refresh', { method: 'POST' })
      await client.refetchQueries({
        type: 'active',
        predicate: query => sources.includes(String(query.queryKey[0])),
      }, { throwOnError: true })
    } catch {
      setError(true)
    } finally {
      setPending(false)
    }
  }
  return <Button type="button" size="md" className="px-3 text-[13px]" variant="outline" loading={pending} onClick={refresh}
    title={probe === 'routes' ? 'Проверить сервисы на маршрутах при следующей синхронизации'
      : probe ? 'Проверить порты и доступность сервисов при следующей синхронизации' : 'Загрузить актуальные данные'}
    aria-label={error ? 'Повторить обновление' : 'Обновить статусы'}>
    <RefreshCw size={14} />
    {error ? 'Повторить' : <span className="hidden sm:inline">Обновить статусы</span>}
  </Button>
}
