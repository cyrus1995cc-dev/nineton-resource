import type { Asset, AssetListResponse, AssetUpdateInput, AuthUser, ImportResponse, InventoryTask, InventoryTaskDetail, ManagedUser, ScannedClaimAsset, Stats } from './types';
import type { Employee, DirectoryStatus, EmployeeMapping, Company, CompanyInput } from './directory';
import { createApiClient, type DownloadFile } from './apiClient';
import { ApiError } from './apiClient';
import type { Flow, FlowDetail, FlowInput } from '../shared/flows';
import type { AssetFilters, AssetOptions } from './assetWorkspace';
import type { AssetCatalogue } from './catalogue';
import type { LabelAsset, LabelTemplate } from './assetLabels';

const authToken = () => typeof localStorage === 'undefined' ? '' : localStorage.getItem('asset_token') ?? '';
const apiBaseUrl = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '');

export const SESSION_EXPIRED_EVENT = 'asset-session-expired';
const request = createApiClient({ baseUrl: apiBaseUrl, getToken: authToken, onSessionExpired: () => {
  localStorage.removeItem('asset_token');
  window.dispatchEvent(new Event(SESSION_EXPIRED_EVENT));
} });

export const api = {
  labelTemplates: () => request<{templates: LabelTemplate[]}>('/api/labels/templates'),
  saveLabelTemplate: (template: LabelTemplate) => request<{template: LabelTemplate}>(`/api/labels/templates${template.id ? '/' + encodeURIComponent(template.id) : ''}`, {method:template.id ? 'PATCH' : 'POST', body:JSON.stringify({...template,expectedVersion:template.version})}),
  deleteLabelTemplate: (template: LabelTemplate) => request(`/api/labels/templates/${encodeURIComponent(template.id)}`, {method:'DELETE',body:JSON.stringify({expectedVersion:template.version})}),
  labelAssets: (assetCodes: string[]) => request<{assets: LabelAsset[]}>('/api/labels/assets', {method:'POST',body:JSON.stringify({assetCodes})}),
  catalogue: () => request<AssetCatalogue>('/api/asset-catalogue'),
  assetCompanies: () => request<{ companies: Pick<Company, 'id' | 'name'>[] }>('/api/asset-catalogue/companies'),
  saveCategory: (id: number | null, input: Record<string, unknown>) => request(id ? `/api/asset-catalogue/categories/${id}` : '/api/asset-catalogue/categories', { method: id ? 'PATCH' : 'POST', body: JSON.stringify(input) }),
  saveCard: (id: number | null, input: Record<string, unknown>) => request(id ? `/api/asset-catalogue/cards/${id}` : '/api/asset-catalogue/cards', { method: id ? 'PATCH' : 'POST', body: JSON.stringify(input) }),
  saveCodeRule: (input: Record<string, unknown>) => request<{ preview: string }>('/api/asset-catalogue/code-rules', { method:'PUT', body:JSON.stringify(input) }),
  previewAssetCode: (prefix: string) => request<{code: string}>(`/api/asset-catalogue/code-preview?${new URLSearchParams({prefix})}`),
  createAsset: (input: Record<string, unknown>) => request<{asset: Asset; replayed?: boolean}>('/api/assets', {method:'POST',body:JSON.stringify(input)}),
  download: (path: string) => request<DownloadFile>(path, {}, 'download'),
  login: async (username: string, password: string) => {
    const result = await request<{ token: string; user: AuthUser }>('/api/auth/login', { method: 'POST', body: JSON.stringify({ username, password }) });
    localStorage.setItem('asset_token', result.token);
    return result.user;
  },
  dingtalkConfig: () => request<{ enabled: boolean; corpId: string; clientId: string }>('/api/auth/dingtalk/config'),
  ssoConfig: () => request<{ enabled: boolean; loginUrl: string }>('/api/auth/sso/config'),
  loginDingTalk: async (code: string) => {
    const result = await request<{ token: string; user: AuthUser }>('/api/auth/dingtalk/login', { method: 'POST', body: JSON.stringify({ code }) });
    localStorage.setItem('asset_token', result.token);
    return result.user;
  },
  me: async () => (await request<{ user: AuthUser }>('/api/auth/me')).user,
  listUsers: () => request<{ users: ManagedUser[] }>('/api/auth/users'),
  updateUser: (id: number, input: { role: AuthUser['role']; active: boolean; employee_id?: number | null }) => request(`/api/auth/users/${id}`, { method: 'PATCH', body: JSON.stringify(input) }),
  bindSSOUser: (targetUserId: number, sourceUserId: number) => request(`/api/auth/users/${targetUserId}/sso-binding`, { method: 'POST', body: JSON.stringify({ sourceUserId }) }),
  listEmployees: (all = false) => request<{ employees: Employee[] }>(`/api/directory/employees?all=${all}`),
  directoryStatus: () => request<DirectoryStatus>('/api/directory/status'),
  listCompanies: () => request<{ companies: Company[] }>('/api/companies'),
  createCompany: (input: CompanyInput) => request<{ company: Company }>('/api/companies', { method: 'POST', body: JSON.stringify(input) }),
  updateCompany: (id: number, input: CompanyInput & { expectedVersion: number }) => request<{ company: Company }>(`/api/companies/${id}`, { method: 'PATCH', body: JSON.stringify(input) }),
  startDirectorySync: () => request<{ runId: number; status: string }>('/api/directory/sync/start', { method: 'POST' }),
  syncDirectory: () => request<{ employees: number; departments: number }>('/api/directory/sync', { method: 'POST' }),
  directorySettings: (input: { rootDepartmentIds: number[]; intervalMinutes: number; defaultCompanyId?: number | null }) => request('/api/directory/settings', { method: 'PUT', body: JSON.stringify(input) }),
  employeeMappings: () => request<{ assets: EmployeeMapping[] }>('/api/directory/mappings'),
  bindAssetEmployees: (items: Array<{ assetCode: string; employeeId: number; expectedVersion: number }>, reason: string) => request<{ bound: number; skipped: number }>('/api/directory/mappings/batch', { method: 'POST', body: JSON.stringify({ items, reason }) }),
  bindAssetEmployee: (code: string, employeeId: number, expectedVersion: number, reason: string) => request(`/api/directory/mappings/${encodeURIComponent(code)}`, { method: 'POST', body: JSON.stringify({ employeeId, expectedVersion, reason }) }),
  setEmployeeActive: (id: number, active: boolean, reason: string) => request(`/api/directory/employees/${id}`, { method: 'PATCH', body: JSON.stringify({ active, reason }) }),
  createUser: (input: { username: string; password: string; display_name: string; role: ManagedUser['role'] }) => request<{ user: ManagedUser }>('/api/auth/users', {
    method: 'POST', body: JSON.stringify(input),
  }),
  logout: async () => {
    try { await request<void>('/api/auth/logout', { method: 'POST' }); }
    catch (err) { if (!(err instanceof ApiError && err.status === 401)) throw err; }
    localStorage.removeItem('asset_token');
  },
  getStats: () => request<Stats>('/api/stats'),
  flowOptions: () => request<{ approvers: AuthUser[];fixedApprover?:AuthUser; employees: Employee[]; notification: { mode: string; message: string } }>('/api/flows/options'),
  requisitionOptions:()=>request<{categories:Array<{id:number;name:string;path:string}>;approver:AuthUser;dingtalk:boolean}>('/api/requisitions/options'),
  createRequisition:(input:{categoryId:number;quantity:number;neededDate:string;purpose:string;requestId:string})=>request<FlowDetail>('/api/requisitions',{method:'POST',body:JSON.stringify(input)}),
  allocateRequisition:(id:number,assetCodes:string[],expectedVersion:number)=>request<FlowDetail>(`/api/flows/${id}/allocation`,{method:'POST',body:JSON.stringify({assetCodes,expectedVersion})}),
  syncOA:(id:number)=>request<FlowDetail>(`/api/flows/${id}/oa-sync`,{method:'POST'}),
  bindOA:(id:number,instanceId:string)=>request<FlowDetail>(`/api/flows/${id}/oa-bind`,{method:'POST',body:JSON.stringify({instanceId})}),
  retryOA:(id:number)=>request(`/api/flows/${id}/oa-retry`,{method:'POST'}),
  listFlows: (params: { scope: string; status: string; search: string; page: number }) => request<{ items: Flow[]; total: number; page: number; pageSize: number }>(`/api/flows?${new URLSearchParams(Object.entries(params).map(([k, v]) => [k, String(v)]))}`),
  getFlow: (id: number) => request<FlowDetail>(`/api/flows/${id}`),
  createFlow: (input: FlowInput) => request<FlowDetail>('/api/flows', { method: 'POST', body: JSON.stringify(input) }),
  actFlow: (id: number, action: 'approve' | 'reject' | 'withdraw', comment: string) => request<FlowDetail>(`/api/flows/${id}/${action}`, { method: 'POST', body: JSON.stringify({ comment }) }),
  commentFlow: (id: number, content: string) => request<FlowDetail>(`/api/flows/${id}/comments`, { method: 'POST', body: JSON.stringify({ content }) }),
  assetOptions: (scope: string) => request<AssetOptions>(`/api/assets/options?${new URLSearchParams({ scope })}`),
  listAssets: (params: Partial<AssetFilters> & { sort?: string; direction?: string; page?: number; pageSize?: number; scope?: string }) => {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) if (value) query.set(key, String(value));
    return request<AssetListResponse>(`/api/assets?${query}`);
  },
  getAsset: (assetCode: string) => request<Asset>(`/api/assets/${encodeURIComponent(assetCode)}`),
  previewScannedClaim: (code: string) => request<ScannedClaimAsset>(`/api/assets/${encodeURIComponent(code)}/claim`),
  createScannedClaim: (code: string, input: {note: string; requestId: string}) => request<FlowDetail>(`/api/assets/${encodeURIComponent(code)}/claim`, {method: 'POST', body: JSON.stringify(input)}),
  updateAsset: (assetCode: string, input: AssetUpdateInput) => request<{ asset: Asset; event: unknown }>(`/api/assets/${encodeURIComponent(assetCode)}`, {
    method: 'PATCH', body: JSON.stringify(input),
  }),
  saveQr: (assetCode: string, raw: string) => request<{ qr_raw: string; qr_format: string }>(`/api/assets/${encodeURIComponent(assetCode)}/qr`, {
    method: 'POST', body: JSON.stringify({ raw }),
  }),
  previewImport: async (file: File) => {
    const body = new FormData();
    body.append('file', file);
    return request<ImportResponse>('/api/imports/preview', { method: 'POST', body });
  },
  confirmImport: (input: Pick<ImportResponse, 'batchId'>) => request<{ totalRows: number; newRows: number; updatedRows: number; unchangedRows: number; invalidRows: number }>('/api/imports/confirm', {
    method: 'POST', body: JSON.stringify({ batchId: input.batchId }),
  }),
  listInventoryTasks: () => request<{ tasks: InventoryTask[] }>('/api/inventory/tasks'),
  getInventoryTask: (taskId: number) => request<InventoryTaskDetail>(`/api/inventory/tasks/${taskId}`),
  createInventoryTask: (input: { name: string; location?: string; department?: string; operatorName?: string }) => request<InventoryTaskDetail>('/api/inventory/tasks', {
    method: 'POST', body: JSON.stringify(input),
  }),
  recordInventoryScan: (taskId: number, input: { assetCode: string; actualLocation?: string; note?: string; operatorName?: string }) => request<InventoryTaskDetail & { record: InventoryTaskDetail['records'][number]; replayed?: boolean }>(`/api/inventory/tasks/${taskId}/records`, {
    method: 'POST', body: JSON.stringify(input),
  }),
  completeInventoryTask: (taskId: number, operatorName?: string) => request<InventoryTaskDetail>(`/api/inventory/tasks/${taskId}/complete`, {
    method: 'POST', body: JSON.stringify({ operatorName }),
  }),
};
