import type { ReactNode } from 'react';
import { navigate } from '../../lib/hooks';
import type { Media } from '../../lib/types';
import { Poster } from './Poster';

/** A poster with its title, opening the title page. */
export function PosterCard({ media, badge, children }: { media: Media; badge?: ReactNode; children?: ReactNode }) {
  return (
    <li>
      <button type="button" className="poster-card" onClick={() => navigate(`/watchlist/${media.id}`)}>
        <span className="poster-art">
          <Poster url={media.posterUrl} kind={media.kind} large />
          {badge}
        </span>
        <strong className="clamp">{media.title}</strong>
        {children}
      </button>
    </li>
  );
}
