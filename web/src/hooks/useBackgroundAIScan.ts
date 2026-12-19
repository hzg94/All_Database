import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '@/api/client';
import type { AIScanJob } from '@/types';

interface UseBackgroundAIScanOptions {
  enabled: boolean;
  sseConnected: boolean;
  isModalOpen: boolean;
  onRefreshBootstrap: () => Promise<void>;
  onNotify: (message: string) => void;
}

export function useBackgroundAIScan({
  enabled,
  sseConnected,
  isModalOpen,
  onRefreshBootstrap,
  onNotify,
}: UseBackgroundAIScanOptions) {
  const [backgroundScanJob, setBackgroundScanJob] = useState<AIScanJob | null>(
    null
  );
  const aiScanOpenRef = useRef(false);
  aiScanOpenRef.current = isModalOpen;
  const prevScanStateRef = useRef<{ id: string; status: string } | null>(null);
  const refreshRef = useRef(onRefreshBootstrap);
  refreshRef.current = onRefreshBootstrap;

  const primeBackgroundScanJob = useCallback((job: AIScanJob | null) => {
    if (job) {
      prevScanStateRef.current = { id: job.id, status: job.status };
      setBackgroundScanJob(job);
    } else {
      prevScanStateRef.current = null;
      setBackgroundScanJob(null);
    }
  }, []);

  const resetBackgroundScanJob = useCallback(() => {
    setBackgroundScanJob(null);
    prevScanStateRef.current = null;
  }, []);

  const syncBackgroundScanJob = useCallback(
    (job: AIScanJob | null) => {
      setBackgroundScanJob(job);
      if (!job) {
        prevScanStateRef.current = null;
        return;
      }
      const prev = prevScanStateRef.current;
      prevScanStateRef.current = { id: job.id, status: job.status };

      const transitionedFromRunning =
        prev &&
        prev.id === job.id &&
        prev.status === 'running' &&
        job.status !== 'running';

      if (transitionedFromRunning) {
        if (job.status === 'completed') {
          void refreshRef.current();
        }
        if (!aiScanOpenRef.current) {
          if (job.status === 'completed') {
            if (
              job.applyResult &&
              (job.applyResult.createdSeriesCount > 0 ||
                job.applyResult.boundFilesCount > 0)
            ) {
              onNotify(
                `后台 AI 扫描入库完成：新增 ${job.applyResult.createdSeriesCount} 部、关联 ${job.applyResult.updatedSeriesCount} 部，绑定 ${job.applyResult.boundFilesCount} 个文件`
              );
            } else if ((job.preview?.groups?.length ?? 0) > 0 && !job.autoImport) {
              onNotify(
                `后台 AI 扫描完成：识别 ${job.preview?.groups.length ?? 0} 部影视（${job.preview?.identifiedFiles ?? 0} 个文件），请点击右下角卡片确认入库`
              );
            } else {
              onNotify('后台 AI 扫描完成：暂无待入库的新增视频文件');
            }
          } else if (job.status === 'stopped') {
            onNotify(
              `后台 AI 扫描已停止，已保留 ${job.preview?.groups?.length ?? 0} 部已识别影视`
            );
          } else if (job.status === 'failed') {
            onNotify(`后台 AI 扫描失败：${job.error || '请检查 AI 模型配置'}`);
          }
        }
      }
    },
    [onNotify]
  );

  useEffect(() => {
    if (!enabled || backgroundScanJob?.status !== 'running' || sseConnected) {
      return;
    }
    const timer = window.setInterval(() => {
      api
        .getBackgroundAIScan()
        .then((res) => {
          syncBackgroundScanJob(res.job);
        })
        .catch(() => {});
    }, 2500);
    return () => window.clearInterval(timer);
  }, [enabled, backgroundScanJob?.status, sseConnected, syncBackgroundScanJob]);

  return {
    backgroundScanJob,
    syncBackgroundScanJob,
    primeBackgroundScanJob,
    resetBackgroundScanJob,
  };
}
