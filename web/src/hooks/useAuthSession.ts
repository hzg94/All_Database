import { useCallback, useEffect, useState } from 'react';
import { ApiError, api, setStoredToken } from '@/api/client';
import type {
  AIScanJob,
  BootstrapPayload,
  SetupOwnerPayload,
  UserProfile,
} from '@/types';

interface UseAuthSessionOptions {
  onNotify: (message: string) => void;
  onPrimeBackgroundScan: (job: AIScanJob | null) => void;
  onSignedIn: () => void;
  onSignedOut: () => void;
  onResetComplete: () => void;
}

export function useAuthSession({
  onNotify,
  onPrimeBackgroundScan,
  onSignedIn,
  onSignedOut,
  onResetComplete,
}: UseAuthSessionOptions) {
  const [authReady, setAuthReady] = useState(false);
  const [isInitialized, setIsInitialized] = useState(false);
  const [activeUser, setActiveUser] = useState<UserProfile | null>(null);
  const [data, setData] = useState<BootstrapPayload | null>(null);

  const refreshBootstrap = useCallback(async () => {
    try {
      const boot = await api.getBootstrap();
      setData(boot);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setActiveUser(null);
      }
    }
  }, []);

  const loadSessionWorkspace = useCallback(
    async (isActive?: () => boolean) => {
      const [boot, bgScan] = await Promise.all([
        api.getBootstrap(),
        api.getBackgroundAIScan().catch(() => ({ ok: false, job: null })),
      ]);
      if (isActive && !isActive()) return;
      setData(boot);
      if (bgScan.job) {
        onPrimeBackgroundScan(bgScan.job);
      }
    },
    [onPrimeBackgroundScan]
  );

  useEffect(() => {
    let active = true;
    api
      .getAuthStatus()
      .then(async (st) => {
        if (!active) return;
        setIsInitialized(st.initialized);
        if (st.user) {
          setActiveUser(st.user);
          try {
            await loadSessionWorkspace(() => active);
          } catch (err) {
            if (!active) return;
            if (err instanceof ApiError && err.status === 401) {
              setStoredToken('');
            }
            setActiveUser(null);
          }
        }
      })
      .catch(() => {})
      .finally(() => {
        if (active) setAuthReady(true);
      });
    return () => {
      active = false;
    };
  }, [loadSessionWorkspace]);

  const handleLogin = async (
    identifier: string,
    password: string,
    rememberMe: boolean,
    totpCode?: string
  ) => {
    try {
      const res = await api.login({
        identifier,
        password,
        totpCode,
        rememberMe,
      });
      setStoredToken(res.token, rememberMe);
      setActiveUser(res.user);
      setIsInitialized(true);
      await loadSessionWorkspace();
      onSignedIn();
      onNotify(`欢迎回来，${res.user.displayName}`);
      return { ok: true };
    } catch (err) {
      if (err instanceof ApiError) {
        return {
          ok: false,
          error: err.message,
          totpRequired: err.totpRequired,
        };
      }
      return { ok: false, error: '登录请求异常' };
    }
  };

  const handleInitializeOwner = async (
    payload: SetupOwnerPayload,
    rememberMe: boolean
  ) => {
    try {
      const res = await api.setupOwner({ ...payload, rememberMe });
      setStoredToken(res.token, rememberMe);
      setActiveUser(res.user);
      setIsInitialized(true);
      await loadSessionWorkspace();
      onSignedIn();
      onNotify(`实例初始化完成，已关闭公开注册，欢迎 ${res.user.displayName}`);
      return { ok: true };
    } catch (err) {
      return {
        ok: false,
        error: err instanceof Error ? err.message : '初始化失败',
      };
    }
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } catch {
      // ignore
    }
    setStoredToken('');
    onSignedOut();
    setActiveUser(null);
    onNotify('已安全退出当前账号');
  };

  const handleResetInstance = async () => {
    await api.resetInstance();
    setStoredToken('');
    onResetComplete();
    setActiveUser(null);
    setIsInitialized(false);
    onNotify('已重置账号初始化状态，可重新配置管理员');
  };

  return {
    authReady,
    isInitialized,
    activeUser,
    setActiveUser,
    data,
    setData,
    refreshBootstrap,
    handleLogin,
    handleInitializeOwner,
    handleLogout,
    handleResetInstance,
  };
}
