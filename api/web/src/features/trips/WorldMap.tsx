import { useEffect, useRef, useState } from 'react';
import type { LayerGroup, Map as LeafletMap } from 'leaflet';
import { useI18n } from '../../i18n';
import type { WorldCountry } from '../../lib/types';
import { useWorld } from './countries';

/**
 * The countries colored by status. Shapes only, no tile layer: nothing is asked
 * to another site. Keyboard users have the lists below.
 */
export function WorldMap({ countries, nameOf, onSelect }: { countries: WorldCountry[]; nameOf: (code: string) => string; onSelect: (code: string) => void }) {
  const { t } = useI18n();
  const world = useWorld();
  const holder = useRef<HTMLDivElement>(null);
  const map = useRef<{ map: LeafletMap; layer: LayerGroup; L: typeof import('leaflet') }>(undefined);
  const [ready, setReady] = useState(false);
  // The latest ones: the shapes are only redrawn when a status changes.
  const latest = useRef({ nameOf, onSelect });
  latest.current = { nameOf, onSelect };
  const signature = JSON.stringify(countries.map((country) => [country.code, country.status]));

  useEffect(() => {
    let cancelled = false;
    let observer: ResizeObserver | undefined;
    void (async () => {
      const [module] = await Promise.all([import('leaflet'), import('leaflet/dist/leaflet.css')]);
      if (cancelled || !holder.current) return;
      const L = module.default;
      const created = L.map(holder.current, { attributionControl: false, scrollWheelZoom: false, zoomSnap: 0.1, minZoom: 0, maxZoom: 6 });
      // Everything the shapes cover (no Antarctica). The box of the map has the same proportions.
      const whole = L.latLngBounds([-56, -180], [84, 180]);
      created.fitBounds(whole);
      created.setMaxBounds(whole.pad(0.1));
      observer = new ResizeObserver(() => {
        // No animation: the shapes are clipped to the view they were drawn for.
        created.invalidateSize({ animate: false });
        created.fitBounds(whole, { animate: false });
      });
      observer.observe(holder.current);
      map.current = { map: created, layer: L.layerGroup().addTo(created), L };
      setReady(true);
    })();
    return () => {
      cancelled = true;
      observer?.disconnect();
      map.current?.map.remove();
      map.current = undefined;
      setReady(false);
    };
  }, []);

  useEffect(() => {
    const current = map.current;
    if (!current || !world) return;
    const { L, layer } = current;
    layer.clearLayers();
    const statuses = new Map(countries.map((country) => [country.code, country.status]));
    for (const shape of world) {
      const status = statuses.get(shape.code);
      const style = { className: `world-country ${status ?? ''}`, weight: 0.5 };
      let drawn;
      if (shape.polygons.length > 0) {
        drawn = L.geoJSON({ type: 'MultiPolygon', coordinates: shape.polygons } as GeoJSON.MultiPolygon, { style: () => style });
      } else if (status) {
        // Too small to have a shape: a dot, only when it has something to show.
        drawn = L.circleMarker([shape.lat, shape.lon], { ...style, radius: 4 });
      } else continue;
      drawn
        // A text node: names are never read as HTML.
        .bindTooltip(() => document.createTextNode(latest.current.nameOf(shape.code)) as unknown as HTMLElement, { sticky: true })
        .on('click', () => latest.current.onSelect(shape.code))
        .addTo(layer);
    }
  }, [signature, world, ready]);

  return (
    <div className="card world-map-card">
      <div ref={holder} className="world-map" role="region" aria-label={t('trips.worldMap')} />
    </div>
  );
}
