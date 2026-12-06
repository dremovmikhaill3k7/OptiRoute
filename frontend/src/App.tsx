import { FormEvent, useCallback, useEffect, useRef, useState } from 'react'
import maplibregl, { GeoJSONSource, Map as MapLibreMap, VectorTileSource } from 'maplibre-gl'
import {
  AlertTriangle,
  ArrowRight,
  Box,
  Check,
  CircleGauge,
  LocateFixed,
  MapPin,
  Menu,
  Navigation,
  Plus,
  Route,
  SlidersHorizontal,
  Trash2,
  Warehouse,
  X,
} from 'lucide-react'
import { api } from './api'
import type { Coordinates, MarkerRecord, PickMode, RoadSegment, RouteRecord } from './types'

const emptyCollection: GeoJSON.FeatureCollection = { type: 'FeatureCollection', features: [] }

function coordinatesLabel(point: Coordinates | null) {
  return point ? `${point[1].toFixed(5)}, ${point[0].toFixed(5)}` : 'Нажмите «указать»'
}

function markerCollection(markers: MarkerRecord[]): GeoJSON.FeatureCollection {
  return {
    type: 'FeatureCollection',
    features: markers.map((marker) => ({
      type: 'Feature',
      id: marker.id,
      properties: { ...marker },
      geometry: { type: 'Point', coordinates: [marker.longitude, marker.latitude] },
    })),
  }
}

function App() {
  const mapContainer = useRef<HTMLDivElement>(null)
  const mapRef = useRef<MapLibreMap | null>(null)
  const pickModeRef = useRef<PickMode>(null)
  const markersRef = useRef<MarkerRecord[]>([])
  const [sidebarOpen, setSidebarOpen] = useState(true)
  const [tab, setTab] = useState<'route' | 'objects'>('route')
  const [pickMode, setPickMode] = useState<PickMode>(null)
  const [origin, setOrigin] = useState<Coordinates | null>(null)
  const [destination, setDestination] = useState<Coordinates | null>(null)
  const [route, setRoute] = useState<RouteRecord | null>(null)
  const [routeLoading, setRouteLoading] = useState(false)
  const [markers, setMarkers] = useState<MarkerRecord[]>([])
  const [markerPoint, setMarkerPoint] = useState<Coordinates | null>(null)
  const [selectedRoad, setSelectedRoad] = useState<RoadSegment | null>(null)
  const [roadLoad, setRoadLoad] = useState(0)
  const [health, setHealth] = useState<'online' | 'degraded' | 'offline'>('offline')
  const [toast, setToast] = useState<string | null>(null)

  const notify = useCallback((message: string) => {
    setToast(message)
    window.setTimeout(() => setToast(null), 3600)
  }, [])

  const loadMarkers = useCallback(async () => {
    try {
      setMarkers(await api.markers())
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Не удалось загрузить метки')
    }
  }, [notify])

  useEffect(() => {
    pickModeRef.current = pickMode
  }, [pickMode])

  useEffect(() => {
    void loadMarkers()
    void api.health().then((result) => setHealth(result.status === 'ok' ? 'online' : 'degraded')).catch(() => setHealth('offline'))
  }, [loadMarkers])

  useEffect(() => {
    if (!mapContainer.current || mapRef.current) return

    const map = new maplibregl.Map({
      container: mapContainer.current,
      center: [37.6176, 55.7522],
      zoom: 12.35,
      minZoom: 10,
      maxZoom: 18,
      attributionControl: false,
      style: {
        version: 8,
        sources: {},
        layers: [{ id: 'background', type: 'background', paint: { 'background-color': '#edf0ea' } }],
      },
    })

    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'bottom-right')
    map.addControl(new maplibregl.AttributionControl({ compact: true, customAttribution: '© OpenStreetMap' }), 'bottom-right')

    map.on('load', () => {
      map.addSource('roads', {
        type: 'vector',
        tiles: [`${window.location.origin}/api/tiles/{z}/{x}/{y}.pbf`],
        minzoom: 0,
        maxzoom: 22,
      })
      map.addLayer({
        id: 'roads-shadow',
        type: 'line',
        source: 'roads',
        'source-layer': 'roads',
        paint: {
          'line-color': '#ffffff',
          'line-width': ['interpolate', ['linear'], ['zoom'], 10, 4, 16, 11],
          'line-opacity': 0.96,
        },
      })
      map.addLayer({
        id: 'roads-load',
        type: 'line',
        source: 'roads',
        'source-layer': 'roads',
        paint: {
          'line-color': [
            'interpolate', ['linear'], ['coalesce', ['get', 'load_factor'], 0],
            0, '#4fa772', 0.55, '#80b85b', 0.75, '#e8b63d', 0.95, '#eb7c35', 1.15, '#cf3f42',
          ],
          'line-width': ['interpolate', ['linear'], ['zoom'], 10, 2, 16, 7],
          'line-opacity': 0.96,
        },
      })
      map.addLayer({
        id: 'roads-label',
        type: 'symbol',
        source: 'roads',
        'source-layer': 'roads',
        minzoom: 11,
        filter: ['!=', ['get', 'name'], ''],
        layout: {
          'symbol-placement': 'line',
          'symbol-spacing': ['interpolate', ['linear'], ['zoom'], 11, 420, 16, 260],
          'text-field': ['get', 'name'],
          'text-font': ['Manrope Variable'],
          'text-size': ['interpolate', ['linear'], ['zoom'], 11, 10, 14, 12, 17, 14],
          'text-letter-spacing': 0.015,
          'text-max-angle': 35,
          'text-padding': 3,
          'text-keep-upright': true,
          'text-optional': true,
        },
        paint: {
          'text-color': '#435149',
          'text-halo-color': 'rgba(248, 249, 246, 0.96)',
          'text-halo-width': 2,
          'text-halo-blur': 0.4,
        },
      })
      map.addLayer({
        id: 'roads-hit',
        type: 'line',
        source: 'roads',
        'source-layer': 'roads',
        paint: { 'line-color': 'rgba(0,0,0,0)', 'line-width': 18 },
      })
      map.addSource('route', { type: 'geojson', data: emptyCollection })
      map.addLayer({
        id: 'route-casing', type: 'line', source: 'route',
        paint: { 'line-color': '#ffffff', 'line-width': 9, 'line-opacity': 0.95 },
      })
      map.addLayer({
        id: 'route-line', type: 'line', source: 'route',
        paint: { 'line-color': '#172820', 'line-width': 5, 'line-opacity': 1 },
      })
      map.addSource('route-points', { type: 'geojson', data: emptyCollection })
      map.addLayer({
        id: 'route-points-ring', type: 'circle', source: 'route-points',
        paint: { 'circle-radius': 8, 'circle-color': '#ffffff', 'circle-stroke-width': 2, 'circle-stroke-color': '#172820' },
      })
      map.addLayer({
        id: 'route-points-dot', type: 'circle', source: 'route-points',
        paint: { 'circle-radius': 3.5, 'circle-color': ['match', ['get', 'kind'], 'origin', '#4fa772', '#e46d43'] },
      })
      map.addSource('markers', { type: 'geojson', data: markerCollection(markersRef.current) })
      map.addLayer({
        id: 'markers-ring', type: 'circle', source: 'markers',
        paint: { 'circle-radius': 11, 'circle-color': '#ffffff', 'circle-stroke-width': 1, 'circle-stroke-color': '#d9ded6' },
      })
      map.addLayer({
        id: 'markers-dot', type: 'circle', source: 'markers',
        paint: { 'circle-radius': 6, 'circle-color': ['match', ['get', 'markerType'], 'warehouse', '#172820', 'delivery', '#e46d43', '#5c7be5'] },
      })
    })

    map.on('click', (event) => {
      const currentMode = pickModeRef.current
      if (!currentMode) return
      const point: Coordinates = [event.lngLat.lng, event.lngLat.lat]
      if (currentMode === 'origin') setOrigin(point)
      if (currentMode === 'destination') setDestination(point)
      if (currentMode === 'marker') setMarkerPoint(point)
      setPickMode(null)
    })

    map.on('click', 'roads-hit', (event) => {
      if (pickModeRef.current) return
      const id = Number(event.features?.[0]?.properties?.id)
      if (!id) return
      void api.road(id).then((road) => {
        setSelectedRoad(road)
        setRoadLoad(road.currentLoad)
      }).catch((error) => notify(error instanceof Error ? error.message : 'Ошибка'))
    })
    map.on('mouseenter', 'roads-hit', () => { if (!pickModeRef.current) map.getCanvas().style.cursor = 'pointer' })
    map.on('mouseleave', 'roads-hit', () => { if (!pickModeRef.current) map.getCanvas().style.cursor = '' })

    mapRef.current = map
    return () => {
      map.remove()
      mapRef.current = null
    }
  }, [notify])

  useEffect(() => {
    markersRef.current = markers
    const map = mapRef.current
    if (!map?.isStyleLoaded()) return
    ;(map.getSource('markers') as GeoJSONSource | undefined)?.setData(markerCollection(markers))
  }, [markers])

  useEffect(() => {
    const map = mapRef.current
    if (!map?.isStyleLoaded()) return
    const features: GeoJSON.Feature[] = []
    if (origin) features.push({ type: 'Feature', properties: { kind: 'origin' }, geometry: { type: 'Point', coordinates: origin } })
    if (destination) features.push({ type: 'Feature', properties: { kind: 'destination' }, geometry: { type: 'Point', coordinates: destination } })
    ;(map.getSource('route-points') as GeoJSONSource | undefined)?.setData({ type: 'FeatureCollection', features })
  }, [origin, destination])

  useEffect(() => {
    const canvas = mapRef.current?.getCanvas()
    if (canvas) canvas.style.cursor = pickMode ? 'crosshair' : ''
  }, [pickMode])

  const buildRoute = async () => {
    if (!origin || !destination) return
    setRouteLoading(true)
    try {
      const result = await api.route(origin, destination)
      setRoute(result)
      const map = mapRef.current
      if (map) {
        const feature: GeoJSON.Feature = { type: 'Feature', properties: {}, geometry: result.geometry }
        ;(map.getSource('route') as GeoJSONSource).setData(feature)
        const bounds = result.geometry.coordinates.reduce(
          (current, coordinate) => current.extend(coordinate),
          new maplibregl.LngLatBounds(result.geometry.coordinates[0], result.geometry.coordinates[0]),
        )
        map.fitBounds(bounds, { padding: { top: 100, bottom: 90, left: sidebarOpen ? 420 : 90, right: 90 }, maxZoom: 15 })
      }
      if (result.warning) notify(result.warning)
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Не удалось построить маршрут')
    } finally {
      setRouteLoading(false)
    }
  }

  const saveRoadLoad = async () => {
    if (!selectedRoad) return
    try {
      const updated = await api.updateRoad(selectedRoad.id, roadLoad)
      setSelectedRoad(updated)
      const source = mapRef.current?.getSource('roads') as VectorTileSource | undefined
      source?.setTiles([`${window.location.origin}/api/tiles/{z}/{x}/{y}.pbf?v=${Date.now()}`])
      notify('Загрузка участка обновлена')
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Не удалось сохранить')
    }
  }

  const createMarker = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!markerPoint) return
    const form = new FormData(event.currentTarget)
    try {
      await api.createMarker({
        title: String(form.get('title')),
        markerType: String(form.get('markerType')),
        description: String(form.get('description')),
        longitude: markerPoint[0],
        latitude: markerPoint[1],
      })
      setMarkerPoint(null)
      await loadMarkers()
      notify('Метка добавлена')
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Не удалось добавить метку')
    }
  }

  const removeMarker = async (id: number) => {
    try {
      await api.deleteMarker(id)
      await loadMarkers()
      notify('Метка удалена')
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Не удалось удалить метку')
    }
  }

  const flyToMarker = (marker: MarkerRecord) => {
    mapRef.current?.flyTo({ center: [marker.longitude, marker.latitude], zoom: 15 })
  }

  return (
    <main className="app-shell">
      <header className="topbar">
        <button className="icon-button menu-button" aria-label="Открыть панель" onClick={() => setSidebarOpen((open) => !open)}><Menu size={20} /></button>
        <div className="brand-mark"><Navigation size={19} strokeWidth={2.6} /></div>
        <div className="brand-copy"><strong>OptiRoute</strong><span>умная логистика</span></div>
        <div className={`system-status ${health}`}><i />{health === 'online' ? 'Система в норме' : health === 'degraded' ? 'Ограниченный режим' : 'Нет связи'}</div>
      </header>

      <section className="workspace">
        <aside className={`sidebar ${sidebarOpen ? 'open' : ''}`}>
          <div className="tabs">
            <button className={tab === 'route' ? 'active' : ''} onClick={() => setTab('route')}><Route size={16} />Маршрут</button>
            <button className={tab === 'objects' ? 'active' : ''} onClick={() => setTab('objects')}><MapPin size={16} />Объекты <b>{markers.length}</b></button>
          </div>

          {tab === 'route' ? (
            <div className="panel-content">
              <div className="eyebrow">Планирование</div>
              <h1>Новый маршрут</h1>
              <p className="muted">Выберите точки на карте. Система учтёт текущую загрузку дорог.</p>

              <div className="route-fields">
                <div className="route-rail"><i className="start" /><span /><i className="finish" /></div>
                <PointField label="Откуда" value={coordinatesLabel(origin)} active={pickMode === 'origin'} onPick={() => setPickMode('origin')} />
                <PointField label="Куда" value={coordinatesLabel(destination)} active={pickMode === 'destination'} onPick={() => setPickMode('destination')} />
              </div>

              <button className="primary-button" disabled={!origin || !destination || routeLoading} onClick={() => void buildRoute()}>
                {routeLoading ? 'Расчёт…' : 'Построить маршрут'}<ArrowRight size={18} />
              </button>

              {route && (
                <div className="route-summary">
                  <div className="summary-heading"><span><Check size={15} />Маршрут готов</span><em>{route.source === 'valhalla' ? 'Valhalla' : 'Эскиз'}</em></div>
                  <div className="summary-metrics">
                    <div><strong>{route.distanceKm.toFixed(1)}</strong><span>км в пути</span></div>
                    <div><strong>{Math.max(1, Math.round(route.durationSeconds / 60))}</strong><span>минут</span></div>
                  </div>
                  {route.warning && <p className="warning"><AlertTriangle size={15} />{route.warning}</p>}
                </div>
              )}

              <div className="hint-card"><SlidersHorizontal size={18} /><div><strong>Режим диспетчера</strong><span>Нажмите на дорогу, чтобы изменить её загрузку.</span></div></div>
            </div>
          ) : (
            <div className="panel-content objects-panel">
              <div className="eyebrow">Геообъекты</div>
              <h1>Корпоративные метки</h1>
              <p className="muted">Склады, пункты доставки и временные объекты.</p>
              <button className="primary-button" onClick={() => setPickMode('marker')}><Plus size={18} />Добавить на карту</button>
              <div className="marker-list">
                {markers.map((marker) => (
                  <article key={marker.id} onClick={() => flyToMarker(marker)}>
                    <span className={`marker-icon ${marker.markerType}`}>{marker.markerType === 'warehouse' ? <Warehouse size={18} /> : <Box size={18} />}</span>
                    <div><strong>{marker.title}</strong><span>{marker.description || (marker.markerType === 'warehouse' ? 'Склад' : 'Точка маршрута')}</span></div>
                    <button aria-label="Удалить" onClick={(event) => { event.stopPropagation(); void removeMarker(marker.id) }}><Trash2 size={16} /></button>
                  </article>
                ))}
              </div>
            </div>
          )}
        </aside>

        <div className="map-wrap">
          <div ref={mapContainer} className="map" />
          {pickMode && <div className="pick-banner"><LocateFixed size={17} />{pickMode === 'marker' ? 'Укажите место для новой метки' : `Укажите точку «${pickMode === 'origin' ? 'Откуда' : 'Куда'}»`}<button onClick={() => setPickMode(null)}><X size={15} /></button></div>}
          <div className="legend"><span><i className="free" />Свободно</span><span><i className="medium" />Загружено</span><span><i className="heavy" />Перегрузка</span></div>
        </div>

        {selectedRoad && (
          <aside className="road-card">
            <button className="close-button" onClick={() => setSelectedRoad(null)}><X size={18} /></button>
            <div className="road-icon"><CircleGauge size={22} /></div>
            <div className="eyebrow">Дорожный сегмент</div>
            <h2>{selectedRoad.name || 'Без названия'}</h2>
            <div className="road-stats"><span>{selectedRoad.lanes} полосы</span><span>{selectedRoad.maxSpeed} км/ч</span><span>{selectedRoad.highwayType}</span></div>
            <div className="load-heading"><span>Текущая загрузка</span><strong>{Math.round(roadLoad / selectedRoad.capacity * 100)}%</strong></div>
            <input className="load-range" type="range" min="0" max={Math.round(selectedRoad.capacity * 1.3)} step="50" value={roadLoad} onChange={(event) => setRoadLoad(Number(event.target.value))} />
            <div className="load-scale"><span>0</span><span>{selectedRoad.capacity.toLocaleString('ru-RU')} авто/ч</span></div>
            <button className="primary-button compact" onClick={() => void saveRoadLoad()}><Check size={17} />Сохранить</button>
          </aside>
        )}
      </section>

      {markerPoint && (
        <div className="modal-backdrop" onMouseDown={() => setMarkerPoint(null)}>
          <form className="marker-modal" onSubmit={(event) => void createMarker(event)} onMouseDown={(event) => event.stopPropagation()}>
            <button type="button" className="close-button" onClick={() => setMarkerPoint(null)}><X size={18} /></button>
            <div className="modal-icon"><MapPin size={21} /></div>
            <div className="eyebrow">Новый объект</div>
            <h2>Добавить метку</h2>
            <label>Название<input name="title" placeholder="Например, склад «Север»" required maxLength={100} /></label>
            <label>Тип<select name="markerType" defaultValue="warehouse"><option value="warehouse">Склад</option><option value="delivery">Пункт доставки</option><option value="checkpoint">КПП</option></select></label>
            <label>Описание<textarea name="description" placeholder="Дополнительные детали" rows={3} maxLength={500} /></label>
            <button className="primary-button" type="submit"><Plus size={18} />Создать метку</button>
          </form>
        </div>
      )}

      {toast && <div className="toast"><Check size={16} />{toast}</div>}
    </main>
  )
}

function PointField({ label, value, active, onPick }: { label: string; value: string; active: boolean; onPick: () => void }) {
  return (
    <div className={`point-field ${active ? 'active' : ''}`}>
      <div><span>{label}</span><strong>{value}</strong></div>
      <button onClick={onPick} aria-label={`Указать ${label}`}><LocateFixed size={17} /></button>
    </div>
  )
}

export default App
