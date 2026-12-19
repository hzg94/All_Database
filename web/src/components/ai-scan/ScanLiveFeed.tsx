import { AlertTriangle, Check, CheckCircle2, Loader2, Trash2 } from 'lucide-react';
import type { LiveScanFeedItem } from './types';

interface ScanLiveFeedProps {
  items: LiveScanFeedItem[];
}

export function ScanLiveFeed({ items }: ScanLiveFeedProps) {
  if (items.length === 0) return null;
  return (
    <div className="max-h-36 overflow-y-auto rounded-xl border border-slate-900/10 bg-white/55 dark:bg-slate-950/35 divide-y divide-slate-900/[0.06] px-3 py-1">
      {items.map((item) => (
        <div
          key={item.key}
          className="py-1.5 flex items-center justify-between gap-3 text-[11px]"
        >
          <div className="flex items-center gap-2 min-w-0 flex-1">
            {item.status === 'calling' ? (
              <Loader2 className="h-3 w-3 shrink-0 animate-spin text-sky-600" />
            ) : item.status === 'identified' ? (
              <Check className="h-3 w-3 shrink-0 text-emerald-600" />
            ) : item.status === 'skipped' ? (
              <CheckCircle2 className="h-3 w-3 shrink-0 text-slate-400" />
            ) : item.status === 'failed' ? (
              <AlertTriangle className="h-3 w-3 shrink-0 text-rose-600" />
            ) : (
              <Trash2 className="h-3 w-3 shrink-0 text-slate-400" />
            )}
            {typeof item.index === 'number' && (
              <span className="font-mono text-slate-400 shrink-0">
                #{item.index}
              </span>
            )}
            <span className="font-mono text-slate-700 truncate">
              {item.relPath}
            </span>
          </div>
          <span
            className={`shrink-0 font-medium ${
              item.status === 'calling'
                ? 'text-sky-600'
                : item.status === 'identified'
                  ? 'text-emerald-700 dark:text-emerald-300'
                  : item.status === 'skipped'
                    ? 'text-slate-500'
                    : item.status === 'failed'
                      ? 'text-rose-600'
                      : 'text-slate-400'
            }`}
          >
            {item.detail}
          </span>
        </div>
      ))}
    </div>
  );
}
