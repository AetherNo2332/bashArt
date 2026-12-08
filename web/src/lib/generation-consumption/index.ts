export type { GenerationEffectStamped } from "./dedupe";
export { generationEffectApplied, applyGenerationConsumerEffect } from "./dedupe";

export type { GenerationConsumerHandle } from "./lifecycle";
export {
    activeGenerationConsumerController,
    runGenerationConsumer,
    beginGenerationConsumer,
    withGenerationConsumersPaused,
    cancelAndDrainGenerationConsumers,
} from "./lifecycle";

export type {
    GenerationTaskEffectResult,
    GenerationTaskEffectClaim,
    GenerationTaskEffectStore,
    MaterializeGenerationTaskOutput,
    GenerationTaskEffectConsumer,
} from "./materializer";
export {
    createIdempotentMaterializeOutput,
    materializeEffectKey,
    attachNodeEffectKey,
    attachMessageEffectKey,
    agentResumeEffectKey,
    createGenerationTaskMaterializer,
} from "./materializer";
