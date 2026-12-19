import type {
  CreateRevisionRequest,
  LogicalModel,
  LogicalModelDetail,
  LogicalModelPriceSKU,
  LogicalModelRevision,
  LogicalModelRoute,
  UserGroup,
} from './contracts'

export interface LogicalModelCatalogPort {
  listModels(signal?: AbortSignal): Promise<LogicalModel[]>
  getModel(code: string, signal?: AbortSignal): Promise<LogicalModelDetail>
}

export interface LogicalModelAdminPort {
  createModel(model: LogicalModel, signal?: AbortSignal): Promise<LogicalModel>
  updateModel(id: string, model: LogicalModel, signal?: AbortSignal): Promise<LogicalModel>
  archiveModel(id: string, signal?: AbortSignal): Promise<{ status: string }>
  createRevision(
    id: string,
    req: CreateRevisionRequest,
    signal?: AbortSignal,
  ): Promise<LogicalModelRevision>
  createRoute(route: LogicalModelRoute, signal?: AbortSignal): Promise<LogicalModelRoute>
  deleteRoute(id: string, signal?: AbortSignal): Promise<{ status: string }>
  createPriceSKU(sku: LogicalModelPriceSKU, signal?: AbortSignal): Promise<LogicalModelPriceSKU>
  deletePriceSKU(id: string, signal?: AbortSignal): Promise<{ status: string }>
  createUserGroup(group: UserGroup, signal?: AbortSignal): Promise<UserGroup>
  updateUserGroup(id: string, group: UserGroup, signal?: AbortSignal): Promise<UserGroup>
  deleteUserGroup(id: string, signal?: AbortSignal): Promise<{ status: string }>
  setUserGroupChannels(id: string, channelIds: string[], signal?: AbortSignal): Promise<UserGroup>
}
