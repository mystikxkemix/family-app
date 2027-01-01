import { useEffect, useRef, useState } from 'react';
import type { LayerGroup, Map as LeafletMap } from 'leaflet';
import { useI18n } from '../../i18n';
import type { TripDetail } from '../../lib/types';

interface Pin {
  kind: 'stop' | 'stay' | 'sight';
  lat: number;
  lon: number;
  name: string;
  number?: number;
}

function pinsOf(detail: TripDetail): Pin[] {
  const pins: Pin[] = [];
  detail.stops.forEach((stop, index) => {
    if (stop.lat !== null && stop.lon !== null) pins.push({ kind: 'stop', lat: stop.lat, lon: stop.lon, name: stop.name, number: index + 1 });
  });
  for (const option of detail.options) {
    if (option.kind === 'stay' && option.status !== 'option' && option.lat !== null && option.lon !== null) {
      pins.push({ kind: 'stay', lat: option.lat, lon: option.lon, name: option.name });
    }
  }
  for (const sight of detail.sights) {
    if (sight.lat !== null && sight.lon !== null) pins.push({ kind: 'sight', lat: sight.lat, lon: sight.lon, name: sight.name });
  }
  return pins;
}

/** The stops in order, the chosen stays and the sights. Leaflet is loaded only when a map shows. */
export function TripMap({ detail }: { detail: TripDetail }) {
  const { t } = useI18n();
  const holder = useRef<HTMLDivElement>(null);
  const map = useRef<{ map: LeafletMap; layer: LayerGroup; L: typeof import('leaflet') }>(undefined);
  const [ready, setReady] = useState(false);
  const pins = pinsOf(detail);
  // Redraw only when the pins change (the trip is reloaded every 30 s).
  const signature = JSON.stringify(pins);
  const empty = pins.length === 0;

  useEffect(() => {
    if (empty || !holder.current) return;
    let cancelled = false;
    void (async () => {
      const [module] = await Promise.all([import('leaflet'), import('leaflet/dist/leaflet.css')]);
      if (cancelled || !holder.current) return;
      const L = module.default;
      const created = L.map(holder.current, { scrollWheelZoom: false });
      // The site sends no referrer and OpenStreetMap refuses tiles without one.
      L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
        maxZoom: 19,
        attribution: '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">OpenStreetMap</a>',
        referrerPolicy: 'origin',
      }).addTo(created);
      map.current = { map: created, layer: L.layerGroup().addTo(created), L };
      setReady(true);
    })();
    return () => {
      cancelled = true;
      map.current?.map.remove();
      map.current = undefined;
      setReady(false);
    };
  }, [empty]);

  useEffect(() => {
    const current = map.current;
    if (!current) return;
    const { L, layer } = current;
    layer.clearLayers();
    const route = pins.filter((pin) => pin.kind === 'stop').map((pin) => [pin.lat, pin.lon] as [number, number]);
    if (route.length > 1) L.polyline(route, { className: 'map-route', dashArray: '2 8', weight: 3 }).addTo(layer);
    for (const pin of pins) {
      const size = pin.kind === 'stop' ? 28 : 16;
      L.marker([pin.lat, pin.lon], {
        icon: L.divIcon({ className: `map-pin ${pin.kind}`, html: pin.number ? String(pin.number) : '', iconSize: [size, size] }),
        title: pin.name,
        alt: pin.name,
        zIndexOffset: pin.kind === 'stop' ? 100 : 0,
      })
        // A text node: names are never read as HTML.
        .bindPopup(() => document.createTextNode(pin.name) as unknown as HTMLElement)
        .addTo(layer);
    }
    const bounds = L.latLngBounds(pins.map((pin) => [pin.lat, pin.lon] as [number, number]));
    current.map.fitBounds(bounds, { padding: [24, 24], maxZoom: 13 });
  }, [signature, ready]);

  if (empty) return null;
  return (
    <div className="card trip-map-card">
      <div ref={holder} className="trip-map" role="region" aria-label={t('trips.map')} />
    </div>
  );
}
