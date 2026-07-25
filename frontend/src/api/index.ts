import request from './request'

// 认证 API
export const authAPI = {
  login: (data: { username: string; password: string }) => request.post('/auth/login', data),
  register: (data: { username: string; password: string }) => request.post('/auth/register', data),
  getProfile: () => request.get('/user/profile'),
  updateProfile: (data: { uuid?: string }) => request.put('/user/profile', data),
  changePassword: (data: { old_password: string; new_password: string }) => request.post('/user/change-password', data),
  // 普通用户个人接口
  getMyNodes: () => request.get('/user/nodes'),
  getMySubscriptionUrl: () => request.get('/user/subscription-url'),
}

// 服务器 API
export const serverAPI = {
  list: () => request.get('/servers'),
  get: (id: number) => request.get(`/servers/${id}`),
  create: (data: unknown) => request.post('/servers', data),
  update: (id: number, data: unknown) => request.put(`/servers/${id}`, data),
  delete: (id: number) => request.delete(`/servers/${id}`),
  viewNode: (id: number) => request.post(`/servers/${id}/test`),
  sync: (id: number) => request.post(`/xray/services/${id}/sync`),
}

// 节点 API
export const nodeAPI = {
  list: () => request.get('/nodes'),
  get: (id: number) => request.get(`/nodes/${id}`),
  create: (data: unknown) => request.post('/nodes', data),
  update: (id: number, data: unknown) => request.put(`/nodes/${id}`, data),
  delete: (id: number) => request.delete(`/nodes/${id}`),
  toggle: (id: number) => request.post(`/nodes/${id}/toggle`),
  generateRealityKeys: () => request.post('/nodes/generate-reality-keys'),
}

// 用户 API
export const userAPI = {
  list: () => request.get('/users'),
  get: (id: number) => request.get(`/users/${id}`),
  create: (data: unknown) => request.post('/users', data),
  update: (id: number, data: unknown) => request.put(`/users/${id}`, data),
  delete: (id: number) => request.delete(`/users/${id}`),
  userNodes: (id: number) => request.get(`/users/${id}/nodes`),
  batchSetNodes: (id: number, data: { nodeIds: number[] }) => request.put(`/users/${id}/nodes`, data),
  subscriptionUrl: (id: number) => request.get(`/users/${id}/subscription-url`),
  resetTraffic: (id: number) => request.post(`/users/${id}/reset-traffic`),
  resetUuid: (id: number) => request.post(`/users/${id}/reset-uuid`),
}

// 证书上传 API（保存证书/私钥到 backend/ssl 目录）
const toFormData = (file: File) => {
  const fd = new FormData()
  fd.append('file', file)
  return fd
}

export const certAPI = {
  uploadCert: (file: File) =>
    request.post('/nodes/upload-cert', toFormData(file), {
      headers: { 'Content-Type': 'multipart/form-data' },
    }),
  uploadKey: (file: File) =>
    request.post('/nodes/upload-key', toFormData(file), {
      headers: { 'Content-Type': 'multipart/form-data' },
    }),
}

// 统计 API
export const statsAPI = {
  getOverview: () => request.get('/stats/overview'),
  getUserStats: () => request.get('/stats/users'),
  getNodeTraffic: () => request.get('/stats/node-traffic'),
  getTrafficTimeline: (since?: number) => request.get('/stats/traffic-timeline', { params: since ? { since } : undefined }),
  getServerTraffic24h: () => request.get('/stats/server-traffic-24h'),
}

// 设置 API
export const settingsAPI = {
  getSettings: () => request.get('/settings'),
  updateSettings: (data: { free_url: string }) => request.put('/settings', data),
}
