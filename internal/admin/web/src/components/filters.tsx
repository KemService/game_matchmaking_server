import { useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { Check, ListFilter, X, type LucideIcon } from 'lucide-react'
import { Modal } from './ui'

type Values = Record<string, string>

// Ngày chọn theo giờ máy; "to" tính hết ngày nên lấy đầu ngày kế tiếp.
function toParams(values: Values): Values {
  return Object.fromEntries(Object.entries(values).map(([name, value]) => {
    if (name !== 'from' && name !== 'to') return [name, value]
    const day = new Date(value + 'T00:00:00')
    if (name === 'to') day.setDate(day.getDate() + 1)
    return [name, day.toISOString()]
  }))
}

// Bỏ các ô để trống nên count chỉ đếm điều kiện thật sự lọc.
const clean = (values: Values) => Object.fromEntries(
  Object.entries(values).map(([name, value]) => [name, value.trim()]).filter(([, value]) => value))

// useFilters giữ bộ lọc đang áp dụng và dựng tham số cho API.
export function useFilters(initial: Values = {}) {
  const [values, setValues] = useState<Values>(() => clean(initial))
  // params chỉ đổi khi values đổi, dùng làm dependency khi tải danh sách.
  const params = useMemo(() => toParams(values), [values])
  const apply = (next: Values) => setValues(clean(next))
  const count = Object.keys(values).length
  return { values, params, apply, count, active: count > 0, clear: () => setValues({}) }
}

type Filters = ReturnType<typeof useFilters>

// Draft là giá trị đang sửa trong cửa sổ, chưa áp dụng.
export type Draft = { values: Values; set: (name: string, value: string) => void }

// FilterButtons mở cửa sổ bộ lọc và xóa nhanh bộ lọc đang áp dụng.
export function FilterButtons({ filters, children }: { filters: Filters; children: (draft: Draft) => ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" className="button" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <ListFilter size={16} />Filters{filters.active && <span className="count">{filters.count}</span>}
      </button>
      {filters.active && (
        <button type="button" className="button" onClick={filters.clear}><X size={16} />Clear filters</button>
      )}
      {open && <FilterModal filters={filters} onClose={() => setOpen(false)}>{children}</FilterModal>}
    </>
  )
}

// Được tạo mới mỗi lần mở nên bản nháp bắt đầu từ bộ lọc đang áp dụng.
function FilterModal({ filters, onClose, children }: {
  filters: Filters; onClose: () => void; children: (draft: Draft) => ReactNode
}) {
  const [values, setValues] = useState(filters.values)
  const set = (name: string, value: string) => setValues((v) => ({ ...v, [name]: value }))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    // Bộ lọc có thể mở bên trong form khác (cửa sổ chọn người chơi): portal vẫn nổi sự kiện theo cây React.
    e.stopPropagation()
    filters.apply(values)
    onClose()
  }
  return (
    <Modal title={<strong>Filters</strong>} onClose={onClose}>
      <form className="form filter-form" onSubmit={submit}>
        {children({ values, set })}
        <div className="row end">
          <button type="button" className="button" onClick={() => { filters.clear(); onClose() }}>
            <X size={16} />Clear filters
          </button>
          <button className="button primary"><Check size={16} />Filter</button>
        </div>
      </form>
    </Modal>
  )
}

export function SelectFilter({ draft, name, label, options }: {
  draft: Draft; name: string; label: string; options: [value: string, text: string][]
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <select value={draft.values[name] ?? ''} onChange={(e) => draft.set(name, e.target.value)}>
        <option value="">All</option>
        {options.map(([value, text]) => <option key={value} value={value}>{text}</option>)}
      </select>
    </label>
  )
}

export function TextFilter({ draft, name, label, icon: Icon, placeholder }: {
  draft: Draft; name: string; label: string; icon: LucideIcon; placeholder?: string
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <span className="input-icon">
        <Icon size={16} />
        <input type="search" placeholder={placeholder} value={draft.values[name] ?? ''}
          onChange={(e) => draft.set(name, e.target.value)} />
      </span>
    </label>
  )
}

export function DateRange({ draft, label }: { draft: Draft; label: string }) {
  const { from = '', to = '' } = draft.values
  return (
    <div className="date-range">
      <label className="field">
        <span>{label} from</span>
        <input type="date" value={from} max={to || undefined} onChange={(e) => draft.set('from', e.target.value)} />
      </label>
      <label className="field">
        <span>{label} to</span>
        <input type="date" value={to} min={from || undefined} onChange={(e) => draft.set('to', e.target.value)} />
      </label>
    </div>
  )
}
