import type { User } from '@/types'

type Access = Pick<User, 'isActive' | 'expireAt' | 'trafficUsedGb' | 'trafficLimitGb'>

// Account policy only. The tunnel and the entry server are checked separately.
export function accessState(user: Access, now = Date.now()) {
  if (!user.isActive) return 'disabled'
  if (user.expireAt && Date.parse(user.expireAt) <= now) return 'expired'
  if (user.trafficLimitGb > 0 && user.trafficUsedGb >= user.trafficLimitGb) return 'exhausted'
  return 'active'
}

export function expiresSoon(user: Access, now = Date.now()) {
  return !!user.expireAt && accessState(user, now) === 'active' && Date.parse(user.expireAt) <= now + 7 * 86400000
}

export function localMinute(timestamp: string | null) {
  if (!timestamp) return ''
  const date = new Date(timestamp)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

// Omit unchanged values so editing a quota never rounds an existing expiry to the minute.
export function accessChanges(user: Access, limit: number, until: string) {
  return {
    ...(limit !== user.trafficLimitGb && { trafficLimitGb: limit }),
    ...(until !== localMinute(user.expireAt) && { expireAt: until ? new Date(until).toISOString() : null }),
  }
}
