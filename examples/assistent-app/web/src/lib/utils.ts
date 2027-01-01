import { type ClassValue, clsx } from 'clsx'
import { twMerge } from 'tailwind-merge'

export const cn = (...k: ClassValue[]) => twMerge(clsx(k))
