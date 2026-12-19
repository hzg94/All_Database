import { useEffect, useRef, useState } from 'react';
import { BookOpen, Film, Tv } from 'lucide-react';
import { resolveMediaImageUrl } from '@/api/client';

export const BUILTIN_POSTERS: Array<{
  key: string;
  label: string;
  url: string;
  hue: string;
}> = [
  {
    key: 'deep-orbit',
    label: '深空轨道',
    url: '/posters/deep-orbit.jpg',
    hue: '#0EA5E9',
  },
  {
    key: 'nordic-fog',
    label: '北欧迷雾',
    url: '/posters/nordic-fog.jpg',
    hue: '#6366F1',
  },
  {
    key: 'clockwork-district',
    label: '发条街区',
    url: '/posters/clockwork-district.jpg',
    hue: '#D97706',
  },
  {
    key: 'neon-kitchen',
    label: '霓虹后厨',
    url: '/posters/neon-kitchen.jpg',
    hue: '#F43F5E',
  },
  {
    key: 'cyber-anime',
    label: '赛博番剧',
    url: '/posters/cyber-anime.jpg',
    hue: '#8B5CF6',
  },
  {
    key: 'desert-archive',
    label: '荒漠档案',
    url: '/posters/desert-archive.jpg',
    hue: '#10B981',
  },
];

const POSTER_MAP: Record<string, string> = Object.fromEntries(
  BUILTIN_POSTERS.map((p) => [p.key, p.url])
);

interface SeriesPosterProps {
  posterKey: string;
  posterUrl?: string;
  enableImageProxy?: boolean;
  title: string;
  originalTitle?: string;
  year?: number;
  network?: string;
  mediaType?: string;
  accentHue?: string;
  showFallbackCaption?: boolean;
  hoverZoom?: boolean;
  priority?: boolean;
  className?: string;
}

export function SeriesPoster({
  posterKey,
  posterUrl,
  enableImageProxy = true,
  title,
  originalTitle,
  year,
  network,
  mediaType,
  accentHue = '#0EA5E9',
  showFallbackCaption = true,
  hoverZoom = true,
  priority = false,
  className = '',
}: SeriesPosterProps) {
  const [imgFailed, setImgFailed] = useState(false);
  const [imgLoaded, setImgLoaded] = useState(false);
  const imgRef = useRef<HTMLImageElement | null>(null);

  const resolvedUrl =
    resolveMediaImageUrl(posterUrl, enableImageProxy) ||
    (posterKey !== 'typography' ? POSTER_MAP[posterKey] : undefined);

  useEffect(() => {
    setImgFailed(false);
    const el = imgRef.current;
    setImgLoaded(Boolean(el && el.complete && el.naturalWidth > 0));
  }, [posterUrl, posterKey, resolvedUrl]);

  if (resolvedUrl && !imgFailed) {
    return (
      <div className={`relative overflow-hidden bg-[#0f172a] ${className}`}>
        {!imgLoaded && (
          <div
            aria-hidden="true"
            className="absolute inset-0 animate-pulse bg-gradient-to-br from-[#111a2e] via-[#0b1120] to-slate-950"
          />
        )}
        <img
          ref={imgRef}
          src={resolvedUrl}
          alt={`${title} 海报`}
          loading={priority ? 'eager' : 'lazy'}
          referrerPolicy="no-referrer"
          onLoad={() => setImgLoaded(true)}
          onError={() => setImgFailed(true)}
          className={`h-full w-full object-cover transition-all duration-500 ease-out ${
            hoverZoom ? 'group-hover:scale-[1.05]' : ''
          } ${imgLoaded ? 'opacity-100' : 'opacity-0'}`}
        />
      </div>
    );
  }

  const FallbackIcon =
    mediaType === 'manga' ? BookOpen : mediaType === 'movie' ? Film : Tv;

  return (
    <div
      className={`relative flex flex-col justify-between overflow-hidden bg-[#0c1322] p-4 ${className}`}
      style={{
        backgroundImage: `radial-gradient(circle at 82% 16%, ${accentHue}44 0%, transparent 58%), radial-gradient(circle at 18% 88%, ${accentHue}22 0%, transparent 55%), linear-gradient(180deg, rgba(15,23,42,0.35) 0%, rgba(7,11,20,0.96) 100%)`,
      }}
    >
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-2 rounded-lg border border-white/[0.08]"
      />
      {showFallbackCaption ? (
        <div className="relative flex items-center justify-between text-[10px] font-mono uppercase tracking-wider text-white/55">
          <span className="truncate pr-2">
            {network ||
              (mediaType === 'manga'
                ? 'MANGA'
                : mediaType === 'movie'
                  ? 'CINEMA'
                  : 'SERIES')}
          </span>
          <span className="shrink-0 tabular-nums">{year || ''}</span>
        </div>
      ) : (
        <span />
      )}
      <div className="relative my-auto flex flex-col gap-1.5 py-4">
        <FallbackIcon className="h-5 w-5 text-white/45" aria-hidden="true" />
        <p className="text-base sm:text-lg font-bold leading-snug tracking-tight text-white/95 line-clamp-3">
          {title}
        </p>
        {originalTitle && originalTitle !== title && (
          <p className="text-[11px] text-white/55 line-clamp-2">{originalTitle}</p>
        )}
      </div>
      <div className="relative flex items-center gap-2">
        <div
          className="h-0.5 w-8 rounded-full"
          style={{ backgroundColor: accentHue }}
        />
        <div className="h-px flex-1 bg-white/10" />
      </div>
    </div>
  );
}
