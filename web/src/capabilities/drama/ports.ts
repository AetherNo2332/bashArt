import type {
  DramaAutoSplitRequest,
  DramaCreateEpisodesRequest,
  DramaCreateWorkRequest,
  DramaEpisodeContextDTO,
  DramaEpisodeDTO,
  DramaImportChaptersRequest,
  DramaImportResultDTO,
  DramaUpdateSettingsRequest,
  DramaWorkDetailDTO,
  DramaWorkDTO,
} from './contracts'

export interface DramaApiPort {
  listWorks(signal?: AbortSignal): Promise<DramaWorkDTO[]>
  createWork(req: DramaCreateWorkRequest, signal?: AbortSignal): Promise<DramaWorkDTO>
  getWork(workId: string, signal?: AbortSignal): Promise<DramaWorkDetailDTO>
  updateSettings(
    workId: string,
    req: DramaUpdateSettingsRequest,
    signal?: AbortSignal,
  ): Promise<DramaWorkDTO>
  bindProject(workId: string, projectId: string, signal?: AbortSignal): Promise<DramaWorkDTO>
  importChapters(
    workId: string,
    req: DramaImportChaptersRequest,
    signal?: AbortSignal,
  ): Promise<DramaImportResultDTO>
  autoSplitEpisodes(
    workId: string,
    req: DramaAutoSplitRequest,
    signal?: AbortSignal,
  ): Promise<DramaEpisodeDTO[]>
  createEpisodes(
    workId: string,
    req: DramaCreateEpisodesRequest,
    signal?: AbortSignal,
  ): Promise<DramaEpisodeDTO[]>
  listEpisodes(workId: string, signal?: AbortSignal): Promise<DramaEpisodeDTO[]>
  getEpisodeContext(
    workId: string,
    episodeId: string,
    signal?: AbortSignal,
  ): Promise<DramaEpisodeContextDTO>
  start(workId: string, signal?: AbortSignal): Promise<DramaWorkDTO>
  pause(workId: string, signal?: AbortSignal): Promise<DramaWorkDTO>
  resume(workId: string, signal?: AbortSignal): Promise<DramaWorkDTO>
}
