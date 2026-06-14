import request from './request'

// 认证 API
export const authAPI = {
  login: (data: { username: string; password: string }) => request.post('/auth/login', data),
  register: (data: { username: string; password: string; email: string }) => request.post('/auth/register', data),
  getProfile: () => request.get('/user/profile'),
  updateProfile: (data: { email: string }) => request.put('/user/profile', data),
  changePassword: (data: { old_password: string; new_password: string }) => request.post('/user/change-password', data),
}

// 服务器 API
export const serverAPI = {
  list: () => request.get('/servers'),
  get: (id: number) => request.get(`/servers/${id}`),
  create: (data: any) => request.post('/servers', data),
  update: (id: number, data: any) => request.put(`/servers/${id}`, data),
  delete: (id: number) => request.delete(`/servers/${id}`),
  testConnection: (id: number) => request.post(`/servers/${id}/test`),
  sync: (id: number) => request.post(`/xray/services/${id}/sync`),
}

// 节点 API
export const nodeAPI = {
  list: () => request.get('/nodes'),
  get: (id: number) => request.get(`/nodes/${id}`),
  create: (data: any) => request.post('/nodes', data),
  update: (id: number, data: any) => request.put(`/nodes/${id}`, data),
  delete: (id: number) => request.delete(`/nodes/${id}`),
  toggle: (id: number) => request.post(`/nodes/${id}/toggle`),
}

// 用户 API
export const userAPI = {
  list: () => request.get('/users'),
  get: (id: number) => request.get(`/users/${id}`),
  create: (data: any) => request.post('/users', data),
  update: (id: number, data: any) => request.put(`/users/${id}`, data),
  delete: (id: number) => request.delete(`/users/${id}`),
}

// 统计 API
export const statsAPI = {
  getOverview: () => request.get('/stats/overview'),
  getUserStats: () => request.get('/stats/users'),
  getTrafficStats: () => request.get('/stats/traffic'),
}
