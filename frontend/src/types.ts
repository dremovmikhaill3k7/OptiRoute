export type Coordinates = [number, number]

export interface MarkerRecord {
  id: number
  title: string
  markerType: string
  description: string
  longitude: number
  latitude: number
}

export interface RoadSegment {
  id: number
  name: string
  highwayType: string
  lanes: number
  maxSpeed: number
  capacity: number
  currentLoad: number
  loadFactor: number
}

export interface RouteRecord {
  geometry: {
    type: 'LineString'
    coordinates: Coordinates[]
  }
  distanceKm: number
  durationSeconds: number
  source: 'valhalla' | 'preview'
  warning?: string
}

export type PickMode = 'origin' | 'destination' | 'marker' | null
