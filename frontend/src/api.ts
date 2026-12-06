import type { Coordinates, MarkerRecord, RoadSegment, RouteRecord } from './types'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...init?.headers,
    },
  })
  if (!response.ok) {
    const body = await response.json().catch(() => ({ error: 'Ошибка сервера' }))
    throw new Error(body.error ?? `HTTP ${response.status}`)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

export const api = {
  health: () => request<{ status: string; database: string; valhalla: string }>('/api/health'),
  markers: () => request<MarkerRecord[]>('/api/markers'),
  createMarker: (marker: Omit<MarkerRecord, 'id'>) =>
    request<MarkerRecord>('/api/markers', { method: 'POST', body: JSON.stringify(marker) }),
  deleteMarker: (id: number) => request<void>(`/api/markers/${id}`, { method: 'DELETE' }),
  road: (id: number) => request<RoadSegment>(`/api/road-segments/${id}`),
  updateRoad: (id: number, currentLoad: number) =>
    request<RoadSegment>(`/api/road-segments/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ currentLoad }),
    }),
  route: (origin: Coordinates, destination: Coordinates) =>
    request<RouteRecord>('/api/routes', {
      method: 'POST',
      body: JSON.stringify({ origin, destination }),
    }),
}
