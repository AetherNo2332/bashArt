export type { GenerationConsumerHandle } from "@/lib/generation-consumption/lifecycle";
export {
    activeGenerationConsumerController,
    runGenerationConsumer,
    beginGenerationConsumer,
    withGenerationConsumersPaused,
    cancelAndDrainGenerationConsumers,
} from "@/lib/generation-consumption/lifecycle";
