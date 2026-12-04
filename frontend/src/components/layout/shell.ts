import type { InjectionKey, Ref } from 'vue'

export const appShellKey: InjectionKey<true> = Symbol('appShell')
export const appSidebarId = 'app-sidebar'
export const personalWorkbenchAccessKey: InjectionKey<Readonly<Ref<boolean>>> = Symbol('personalWorkbenchAccess')
