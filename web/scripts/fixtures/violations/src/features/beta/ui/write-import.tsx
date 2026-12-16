import { setSelection } from '../model/selection'

export function NodeList() {
  return <button onClick={() => setSelection(['node-1'])}>select</button>
}