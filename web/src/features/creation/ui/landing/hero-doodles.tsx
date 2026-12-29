import { memo, useId } from 'react'
import {
  Aperture, BookOpen, Camera, Clapperboard, Cloud, Film, Heart, Image, Laugh,
  MessageCircle, Moon, Music, Orbit, Pencil, Play, Rocket, Send, Smile, Sparkle,
  Sparkles, Star, Sun, WandSparkles, Zap, type LucideIcon,
} from 'lucide-react'

// 固定图案随画面平铺，输入和主题切换时图标位置不变。坐标为图标中心。
const marks: readonly [LucideIcon, number, number, number, number][] = [
  [Sparkle, 18, 18, 12, 8], [Smile, 57, 27, 26, -18], [Zap, 95, 12, 13, 20],
  [Clapperboard, 126, 30, 22, 14], [Heart, 170, 17, 15, -21], [Sparkles, 199, 36, 16, 12],
  [Send, 242, 23, 27, 11], [Music, 278, 14, 14, -13], [Moon, 323, 28, 20, 13],
  [Star, 362, 17, 10, -12], [BookOpen, 25, 64, 23, 19], [Sun, 83, 53, 15, 17],
  [Cloud, 114, 82, 18, -13], [Play, 154, 54, 14, -20], [Orbit, 183, 79, 29, 12],
  [Sparkle, 226, 61, 11, 15], [Camera, 262, 69, 19, -16], [Pencil, 303, 56, 13, -9],
  [Laugh, 352, 65, 22, 24], [Music, 54, 97, 16, -12], [Sparkles, 91, 112, 25, 11],
  [MessageCircle, 140, 106, 15, 19], [Zap, 199, 121, 16, -16], [WandSparkles, 233, 106, 22, 9],
  [Heart, 284, 99, 12, 19], [Film, 314, 112, 24, -24], [Sparkle, 372, 105, 10, 15],
  [Aperture, 21, 135, 26, -14], [Play, 61, 146, 12, 20], [Star, 113, 143, 14, 8],
  [Rocket, 158, 153, 24, -24], [Smile, 222, 162, 18, 19], [Cloud, 262, 143, 23, -17],
  [Sparkle, 295, 159, 13, -12], [Send, 348, 149, 21, 22], [Moon, 38, 185, 18, 8],
  [Camera, 85, 178, 20, -14], [Heart, 129, 195, 21, 15], [Music, 178, 189, 14, 15],
  [Sun, 205, 211, 12, -12], [Image, 250, 188, 17, 12], [Sparkles, 303, 201, 24, -14],
  [Orbit, 362, 191, 19, 18], [Zap, 14, 220, 14, 8], [Send, 65, 213, 17, 12],
  [Sparkle, 106, 228, 10, 15], [Film, 157, 223, 15, -12], [Star, 267, 222, 12, 12],
  [Smile, 335, 223, 17, -19],
]

export const HeroDoodles = memo(function HeroDoodles() {
  const id = useId()
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      className="bc-home-doodles pointer-events-none absolute inset-0 -z-10 size-full"
    >
      <defs>
        <pattern id={id + '-tile'} width="384" height="240" patternUnits="userSpaceOnUse" patternTransform="rotate(-9)">
          {marks.map(([Icon, x, y, size, angle]) => (
            <g key={x + ':' + y} transform={`translate(${x} ${y}) rotate(${angle})`}>
              <Icon x={-size / 2} y={-size / 2} size={size} strokeWidth={1.5} />
            </g>
          ))}
        </pattern>
        <mask id={id + '-mask'} maskUnits="userSpaceOnUse" style={{ maskType: 'alpha' }}>
          <rect width="100%" height="100%" fill={`url(#${id}-tile)`} />
        </mask>
        <linearGradient id={id + '-ink'} x2="100%" y2="30%">
          <stop stopColor="var(--bc-info)" />
          <stop offset="55%" stopColor="var(--bc-success)" />
          <stop offset="100%" stopColor="var(--bc-warning)" />
        </linearGradient>
      </defs>
      <rect width="100%" height="100%" fill={`url(#${id}-ink)`} mask={`url(#${id}-mask)`} />
    </svg>
  )
})
