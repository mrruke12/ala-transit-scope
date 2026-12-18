import { computed, ref, watch } from 'vue'
import * as L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { drawTrips } from './routes-map'
import { AccessibilityLayer } from './accessibility'
import { desktop } from '../wailsjs/go/models'

export function useTargets() {
  const targets = ref<desktop.Target[]>([])
  const area = ref<desktop.Bounds>()
  const mapError=ref('')
  const overlay = new AccessibilityLayer()
  const mapMode = ref<'add-target' | 'inspect' | 'route-origin'>('add-target')
  const choosingOrigin = computed(() => mapMode.value === 'route-origin')
  const origin = ref<desktop.Point>()
  const routeGroup = L.layerGroup()
  const previewGroup = L.layerGroup()
  let previewTimer: ReturnType<typeof setTimeout> | undefined
  let originMarker: L.Marker | undefined
  let map: L.Map
  function refreshSize() {
    if (!map) return
    requestAnimationFrame(() => {
      map.invalidateSize({ animate: false })
      overlay.refresh()
    })
  }
  const markers: L.Marker[] = []
  function setOrigin(point: desktop.Point) {
    origin.value = point
    originMarker?.remove()
    originMarker = L.marker([point.lat, point.lon], {
      draggable:true, icon:L.divIcon({className:'origin-marker',html:'●',iconSize:[26,26]}),
    }).addTo(map)
    originMarker.on('dragend',()=>{
      const p=originMarker!.getLatLng()
      setOrigin(new desktop.Point({lat:p.lat,lon:p.lng}))
    })
  }
  function render() {
    for (const marker of markers) marker.remove()
    markers.length = 0
    targets.value.forEach((target, i) => {
      const marker = L.marker([target.point.lat, target.point.lon], {
        draggable: true,
        icon: L.divIcon({ className: 'goal-marker', html: String(i + 1), iconSize: [28, 28] }),
      }).addTo(map)
      marker.on('dragend', () => {
        const p = marker.getLatLng()
        target.point = new desktop.Point({ lat: p.lat, lon: p.lng })
      })
      markers.push(marker)
    })
  }
  watch(mapMode, mode => overlay.setInspecting(mode === 'inspect'), { immediate: true })
  watch(targets, () => { if (map) render() }, { deep: true })
  return {
    targets, area, mapError, overlay, mapMode, choosingOrigin, origin, refreshSize,
    previewAreas(rings: [number,number][][]) {
      if(previewTimer) clearTimeout(previewTimer)
      previewGroup.clearLayers()
      rings.forEach((ring,i)=>L.polygon(ring,{color:'#145cff',weight:3,fillOpacity:.2,interactive:false}).bindTooltip(String(i+1),{permanent:true,direction:'center'}).addTo(previewGroup))
      previewTimer=setTimeout(()=>previewGroup.clearLayers(),5000)
    },
    drawRoutes(trips: desktop.RouteComparison[], scenario: 'optimistic'|'pessimistic', visible:boolean[]) {
      drawTrips(routeGroup,trips,scenario,visible)
    },
    clearOrigin() { origin.value=undefined;originMarker?.remove();originMarker=undefined;routeGroup.clearLayers() },
    mount(element: HTMLElement) {
      map = L.map(element).setView([43.25, 76.92], 12)
      overlay.addTo(map)
      routeGroup.addTo(map)
      previewGroup.addTo(map)
      L.tileLayer('/map-tiles/{z}/{x}/{y}.png', {
        maxZoom: 19, attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap contributors</a>',
      }).on('loading',()=>{mapError.value=''})
        .on('tileerror',()=>{mapError.value='Не удалось загрузить подложку карты.'}).addTo(map)
      map.on('click', e => {
        if (choosingOrigin.value) {
          setOrigin(new desktop.Point({lat:e.latlng.lat,lon:e.latlng.lng}))
          return
        }
        if (mapMode.value !== 'add-target' || targets.value.length >= 3) return
        targets.value.push(new desktop.Target({
          id: crypto.randomUUID(), name: 'Цель ' + (targets.value.length + 1),
          point: { lat: e.latlng.lat, lon: e.latlng.lng }, weight: 1,
        }))
      })
    },
    fit(bounds: desktop.Bounds) {
      map.fitBounds([[bounds.min.lat, bounds.min.lon], [bounds.max.lat, bounds.max.lon]])
    },
    selectArea() {
      const b = map.getBounds()
      area.value = new desktop.Bounds({ min: {lat:b.getSouth(),lon:b.getWest()}, max:{lat:b.getNorth(),lon:b.getEast()} })
    },
    destroy() { if(previewTimer) clearTimeout(previewTimer);map?.remove() },
  }
}
