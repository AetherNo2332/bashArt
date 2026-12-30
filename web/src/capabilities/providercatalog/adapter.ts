/**
 * providercatalog 能力包 HTTP 适配器。
 *
 * - 只调后端四端点并做 wire DTO 翻译与错误分类；
 * - 不判权限、不校验密钥格式、不缓存目录、不重算定价；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import {
  classifyProviderCatalogError,
  ProviderCatalogError,
  type ProviderCatalogInstallInputDTO,
  type ProviderCatalogInstallResultDTO,
  type ProviderCatalogVerifyRequestDTO,
  type ProviderCatalogVerifyResultDTO,
  type ProviderCatalogViewDTO,
} from './contracts'
import type { ProviderCatalogPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ProviderCatalogAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

function isProviderCatalogError(err: unknown): err is ProviderCatalogError {
  return err instanceof ProviderCatalogError
}

/** 底层错误归一为分类化 ProviderCatalogError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): ProviderCatalogError {
  if (isProviderCatalogError(err)) return err
  if (err instanceof HttpError) {
    return classifyProviderCatalogError(err.status, err.code ?? '', err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return new ProviderCatalogError('aborted', 0, '', err.message)
  }
  const message = err instanceof Error ? err.message : String(err)
  return new ProviderCatalogError('network', 0, '', message)
}

export function createProviderCatalogAdapter(deps: ProviderCatalogAdapterDeps): ProviderCatalogPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  function providerPath(providerId: string, suffix: string): string {
    return `/admin/provider-catalog/${encodeURIComponent(providerId)}/${suffix}`
  }

  return {
    async getCatalog(signal) {
      try {
        return await requestJson<ProviderCatalogViewDTO>(
          joinUrl(baseUrl, '/admin/provider-catalog'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async refreshCatalog(signal) {
      try {
        return await requestJson<ProviderCatalogViewDTO>(
          joinUrl(baseUrl, '/admin/provider-catalog/refresh'),
          { method: 'POST', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async verifyKey(providerId, apiKey, signal) {
      try {
        const body: ProviderCatalogVerifyRequestDTO = { api_key: apiKey }
        return await requestJson<ProviderCatalogVerifyResultDTO>(
          joinUrl(baseUrl, providerPath(providerId, 'verify')),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async install(providerId, input: ProviderCatalogInstallInputDTO, signal) {
      try {
        return await requestJson<ProviderCatalogInstallResultDTO>(
          joinUrl(baseUrl, providerPath(providerId, 'install')),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              name: input.name,
              api_key: input.api_key,
              markup_percent: input.markup_percent,
              models: input.models,
              enabled: input.enabled,
            }),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
