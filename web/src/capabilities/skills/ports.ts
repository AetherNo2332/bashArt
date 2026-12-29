/**
 * skills 能力包客户端端口（按能力轴拆分，对齐 `backend/capability/skills/api/contract.go`）。
 *
 * - 一条能力轴一个接口，消费方按需注入；
 * - 参数与返回值仅引用本包 `contracts.ts` 类型；
 * - 真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  AdminSkillPage,
  AgentSkillDefaultsSnapshotDTO,
  CreateSkillRequest,
  CurationSnapshotDTO,
  InspectSkillZipBundleRequest,
  InstallSkillZipBundleRequest,
  InstallSkillZipBundleResultDTO,
  InstallSkillRequest,
  InstallSkillZipRequest,
  ListAdminSkillsQuery,
  ListSkillsQuery,
  ResolvedSkillsSnapshotDTO,
  SaveSkillFilesRequest,
  SaveSkillFilesResultDTO,
  SetLibraryCategoryRequest,
  SkillCategoryCreateRequest,
  SkillDetailDTO,
  SkillLibraryCategoryDTO,
  SkillListPage,
  SkillSummaryDTO,
  SkillZipBundlePreviewDTO,
  UpdateAgentSkillDefaultsRequest,
  UpdateCurationRequest,
  UpdateSkillRequest,
  UpdateSkillStatusRequest,
  UserSkillStateDTO,
} from './contracts'

/** 用户目录读轴：列表、详情、策划树与运行时已解析指令。 */
export interface SkillsCatalogPort {
  /** `GET /skills` */
  listSkills(query?: ListSkillsQuery, signal?: AbortSignal): Promise<SkillListPage>
  /** `GET /skills/{id}` */
  getSkill(skillId: string, signal?: AbortSignal): Promise<SkillDetailDTO>
  /** `GET /skills/curation` */
  getCuration(signal?: AbortSignal): Promise<CurationSnapshotDTO>
  /** `GET /skills/resolved?scope=` */
  resolveSkills(scope?: string, signal?: AbortSignal): Promise<ResolvedSkillsSnapshotDTO>
  /** `GET /skills/{id}/versions/{versionId}/files` (immutable historical snapshot) */
  readSkillVersionFiles(
    skillId: string,
    versionId: string,
    signal?: AbortSignal,
  ): Promise<SaveSkillFilesResultDTO>
}

/** 用户创作与文件轴：新建、编辑、删除、安装、读写技能包文件。 */
export interface SkillsAuthoringPort {
  /** `POST /skills` */
  createSkill(input: CreateSkillRequest, signal?: AbortSignal): Promise<SkillDetailDTO>
  /** `PUT /skills/{id}` */
  updateSkill(
    skillId: string,
    input: UpdateSkillRequest,
    signal?: AbortSignal,
  ): Promise<SkillDetailDTO>
  /** `DELETE /skills/{id}` */
  deleteSkill(skillId: string, signal?: AbortSignal): Promise<void>
  /** `POST /skills/install` */
  installSkill(input: InstallSkillRequest, signal?: AbortSignal): Promise<SkillDetailDTO>
  /** `POST /skills/install/zip` (multipart local archive upload) */
  installSkillZip(input: InstallSkillZipRequest, signal?: AbortSignal): Promise<SkillDetailDTO>
  /** `POST /skills/install/zip/bundle/inspect` (multipart local archive upload) */
  inspectSkillZipBundle(
    input: InspectSkillZipBundleRequest,
    signal?: AbortSignal,
  ): Promise<SkillZipBundlePreviewDTO>
  /** `POST /skills/install/zip/bundle/install` (multipart local archive upload + selected paths) */
  installSkillZipBundle(
    input: InstallSkillZipBundleRequest,
    signal?: AbortSignal,
  ): Promise<InstallSkillZipBundleResultDTO>
  /** `GET /skills/{id}/files` */
  readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SaveSkillFilesResultDTO>
  /** `PUT /skills/{id}/files` */
  saveSkillFiles(
    skillId: string,
    input: SaveSkillFilesRequest,
    signal?: AbortSignal,
  ): Promise<SaveSkillFilesResultDTO>
  /** `PUT /skills/{id}/status` (owner draft ↔ published; disabled stays admin-only) */
  updateSkillStatus(
    skillId: string,
    input: UpdateSkillStatusRequest,
    signal?: AbortSignal,
  ): Promise<SkillSummaryDTO>
}

/** 用户库与分类轴：收藏、加入、个人分类管理。 */
export interface SkillsLibraryPort {
  /** `POST /skills/{id}/favorite` */
  favoriteSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO>
  /** `DELETE /skills/{id}/favorite` */
  unfavoriteSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO>
  /** `POST /skills/{id}/add` */
  addSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO>
  /** `DELETE /skills/{id}/add` */
  removeSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO>
  /** `PUT /skills/{id}/library-category` */
  setLibraryCategory(
    skillId: string,
    input: SetLibraryCategoryRequest,
    signal?: AbortSignal,
  ): Promise<UserSkillStateDTO>
  /** `GET /skills/categories` */
  listCategories(signal?: AbortSignal): Promise<SkillLibraryCategoryDTO[]>
  /** `POST /skills/categories` */
  createCategory(
    input: SkillCategoryCreateRequest,
    signal?: AbortSignal,
  ): Promise<SkillLibraryCategoryDTO>
  /** `DELETE /skills/categories/{id}` */
  deleteCategory(categoryId: string, signal?: AbortSignal): Promise<void>
}

/** 管理面技能轴：列表、详情、编辑、状态流转、删除与文件读写。 */
export interface SkillsAdminPort {
  /** `GET /admin/skills` */
  listAdminSkills(query?: ListAdminSkillsQuery, signal?: AbortSignal): Promise<AdminSkillPage>
  /** `GET /admin/skills/{id}` */
  getAdminSkill(skillId: string, signal?: AbortSignal): Promise<SkillDetailDTO>
  /** `PUT /admin/skills/{id}` */
  updateAdminSkill(
    skillId: string,
    input: UpdateSkillRequest,
    signal?: AbortSignal,
  ): Promise<SkillDetailDTO>
  /** `PATCH /admin/skills/{id}/status` */
  updateAdminSkillStatus(
    skillId: string,
    input: UpdateSkillStatusRequest,
    signal?: AbortSignal,
  ): Promise<SkillSummaryDTO>
  /** `DELETE /admin/skills/{id}` */
  deleteAdminSkill(skillId: string, signal?: AbortSignal): Promise<void>
  /** `GET /admin/skills/{id}/files` */
  readAdminSkillFiles(skillId: string, signal?: AbortSignal): Promise<SaveSkillFilesResultDTO>
  /** `PUT /admin/skills/{id}/files` */
  saveAdminSkillFiles(
    skillId: string,
    input: SaveSkillFilesRequest,
    signal?: AbortSignal,
  ): Promise<SaveSkillFilesResultDTO>
}

/** 管理面配置轴：广场策划树与 Agent 默认技能配置。 */
export interface SkillsAdminConfigPort {
  /** `GET /admin/skill-curation` */
  getAdminCuration(signal?: AbortSignal): Promise<CurationSnapshotDTO>
  /** `PUT /admin/skill-curation` */
  updateAdminCuration(
    input: UpdateCurationRequest,
    signal?: AbortSignal,
  ): Promise<CurationSnapshotDTO>
  /** `GET /admin/agent/skill-defaults?scope=` */
  getAgentSkillDefaults(
    scope?: string,
    signal?: AbortSignal,
  ): Promise<AgentSkillDefaultsSnapshotDTO>
  /** `PUT /admin/agent/skill-defaults` */
  updateAgentSkillDefaults(
    input: UpdateAgentSkillDefaultsRequest,
    signal?: AbortSignal,
  ): Promise<AgentSkillDefaultsSnapshotDTO>
}
