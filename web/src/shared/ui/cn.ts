import { clsx, type ClassValue } from 'clsx'
import { extendTailwindMerge } from 'tailwind-merge'

const mergeClasses = extendTailwindMerge({
  extend: {
    classGroups: {
      'font-size': [
        {
          text: ['nano', 'label', 'caption', 'ui', 'body', 'heading', 'title', 'page-title', 'display'],
        },
      ],
      h: [
        {
          h: ['control', 'control-sm', 'control-lg'],
        },
      ],
    },
  },
})

/** Merge conditional and conflicting utility classes with the greenfield token utilities. */
export function cn(...inputs: ClassValue[]): string {
  return mergeClasses(clsx(inputs))
}
