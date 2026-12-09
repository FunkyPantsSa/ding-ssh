// 封装分组管理的 Wails 绑定。
// 分组使用完整路径（例如 生产环境/华东）作为标识。
import {AddGroups, GetGroups, RemoveGroup, RenameGroup} from './backend'

export const groupService = {
  list: (): Promise<string[]> => GetGroups(),
  /** 新建分组路径；后端会补齐祖先层级。 */
  addMany: (paths: string[]): Promise<void> => AddGroups(paths),
  /** 只修改最后一段名称；后端级联更新子孙分组与服务器。 */
  rename: (path: string, newLeaf: string): Promise<void> => RenameGroup(path, newLeaf),
  /** keepChildren=true 时保留子分组并上移一级，false 时递归删除。 */
  remove: (path: string, keepChildren = false): Promise<void> => RemoveGroup(path, keepChildren),
}
