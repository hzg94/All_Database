import type { DownloadClientImplementation } from '@/types';

export interface DownloadClientPreset {
  implementation: DownloadClientImplementation;
  label: string;
  protocol: 'Torrent' | 'Usenet';
  badge: string;
  defaultPort: number;
  defaultUrlBase: string;
  defaultCategory: string;
  authMode: 'userpass' | 'passwordOnly' | 'tokenOnly' | 'apikeyAndOptionalBasic';
  rpcHint: string;
  description: string;
}

export const DOWNLOAD_CLIENT_PRESETS: DownloadClientPreset[] = [
  {
    implementation: 'qBittorrent',
    label: 'qBittorrent',
    protocol: 'Torrent',
    badge: 'BT / PT 主力',
    defaultPort: 8080,
    defaultUrlBase: '',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/api/v2',
    description: '支持分类自动归档、多标签、子目录布局、首尾分片优先与分享率限制',
  },
  {
    implementation: 'Transmission',
    label: 'Transmission',
    protocol: 'Torrent',
    badge: 'PT 轻量保种',
    defaultPort: 9091,
    defaultUrlBase: '/transmission/rpc',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/transmission/rpc',
    description: '低内存占用，适合 NAS 7×24 大规模挂机保种与独立目录分发',
  },
  {
    implementation: 'Deluge',
    label: 'Deluge',
    protocol: 'Torrent',
    badge: 'BT 抢速盒子',
    defaultPort: 8112,
    defaultUrlBase: '/json',
    defaultCategory: 'tv-sonarr',
    authMode: 'passwordOnly',
    rpcHint: '/json',
    description: '通过 Deluge WebUI JSON-RPC 连接（需启用 Label 插件以支持分类）',
  },
  {
    implementation: 'rTorrent',
    label: 'rTorrent',
    protocol: 'Torrent',
    badge: 'Seedbox 常用',
    defaultPort: 8080,
    defaultUrlBase: '/RPC2',
    defaultCategory: 'tv-sonarr',
    authMode: 'userpass',
    rpcHint: '/RPC2',
    description: '通过 XML-RPC / ruTorrent HTTP RPC 通道连接高性能专用盒子',
  },
  {
    implementation: 'Aria2',
    label: 'Aria2',
    protocol: 'Torrent',
    badge: 'JSON-RPC',
    defaultPort: 6800,
    defaultUrlBase: '/jsonrpc',
    defaultCategory: 'tv-sonarr',
    authMode: 'tokenOnly',
    rpcHint: '/jsonrpc',
    description: '支持 BT 磁力与多线程协议，使用 rpc-secret Token 令牌鉴权',
  },
  {
    implementation: 'SABnzbd',
    label: 'SABnzbd',
    protocol: 'Usenet',
    badge: 'Usenet',
    defaultPort: 8085,
    defaultUrlBase: '',
    defaultCategory: 'tv',
    authMode: 'apikeyAndOptionalBasic',
    rpcHint: '/api',
    description: '主流 Usenet 自动解压与校验下载器，使用完整 API Key 通信',
  },
  {
    implementation: 'NZBGet',
    label: 'NZBGet',
    protocol: 'Usenet',
    badge: 'Usenet C++',
    defaultPort: 6789,
    defaultUrlBase: '/jsonrpc',
    defaultCategory: 'tv',
    authMode: 'userpass',
    rpcHint: '/jsonrpc',
    description: '轻量高速 C++ Usenet 客户端，使用 ControlUsername 与密码认证',
  },
];

export function getClientPreset(
  impl: DownloadClientImplementation
): DownloadClientPreset {
  return (
    DOWNLOAD_CLIENT_PRESETS.find((p) => p.implementation === impl) ??
    DOWNLOAD_CLIENT_PRESETS[0]
  );
}


export type ModalSection = 'connection' | 'paths' | 'behavior';

export const MODAL_SECTION_ORDER: ModalSection[] = ['connection', 'paths', 'behavior'];

export const QUICK_TAGS = ['剧脉自动化', 'PT保种', '洗版升级', '新番追更'];

export const SEED_TIME_PRESETS: ReadonlyArray<readonly [string, number]> = [
  ['不限', 0],
  ['3天 (H&R)', 4320],
  ['10天', 14400],
  ['30天', 43200],
];
