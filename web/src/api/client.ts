import { authApi } from './auth';
import { seriesApi } from './series';
import { activityApi } from './activity';
import { settingsApi } from './settings';
import { filesApi } from './files';

export {
  ApiError,
  getStoredToken,
  resolveMediaImageUrl,
  setStoredToken,
} from './http';
export { normalizeAIScanJob, normalizeBootstrapPayload } from './normalizers';

export const api = {
  ...authApi,
  ...seriesApi,
  ...activityApi,
  ...settingsApi,
  ...filesApi,
};
