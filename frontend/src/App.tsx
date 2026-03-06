import { FormEvent, WheelEvent, type Dispatch, type SetStateAction, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import dayjs from 'dayjs'
import { NavLink, Navigate, Route, Routes } from 'react-router-dom'
import {
  Bar,
  BarChart,
  Cell,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  Line,
  LineChart,
  CartesianGrid
} from 'recharts'
import { api } from './api/client'
import {
  AIAdviceResponse,
  AuthResponse,
  Budget,
  ReportSummary,
  TelegramLinkResponse,
  Transaction,
  TxType,
  User
} from './types'

const expenseCategories = [
  'Продукты',
  'Транспорт',
  'Кафе и рестораны',
  'Развлечения',
  'Здоровье',
  'Образование',
  'Жилье',
  'Связь',
  'Одежда',
  'Прочее'
]

const incomeCategories = ['Зарплата', 'Фриланс', 'Подарок', 'Кэшбек', 'Инвестиции', 'Прочее']

const chartPalette = ['#6d83d7', '#9a8ad7', '#75a6d9', '#b496d6', '#6ea8a1', '#cf8fb8']

const parseInputAmount = (value: string): number | null => {
  const normalized = value.replace(',', '.').trim()
  if (normalized === '') {
    return null
  }
  const parsed = Number(normalized)
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return null
  }
  return parsed
}

const asArray = <T,>(value: T[] | null | undefined): T[] => {
  if (Array.isArray(value)) {
    return value
  }
  return []
}

function App() {
  const [token, setToken] = useState<string | null>(localStorage.getItem('fintrack_token'))
  const [user, setUser] = useState<User | null>(null)
  const [authMode, setAuthMode] = useState<'login' | 'register'>('login')
  const [authForm, setAuthForm] = useState({ email: '', password: '', fullName: '' })

  const [month, setMonth] = useState(dayjs().format('YYYY-MM'))
  const [transactions, setTransactions] = useState<Transaction[]>([])
  const [budgets, setBudgets] = useState<Budget[]>([])
  const [summary, setSummary] = useState<ReportSummary | null>(null)
  const [advice, setAdvice] = useState<AIAdviceResponse | null>(null)
  const [telegramLink, setTelegramLink] = useState<TelegramLinkResponse | null>(null)

  const [txForm, setTxForm] = useState({
    type: 'expense' as TxType,
    category: 'Продукты',
    amount: '',
    description: '',
    transaction_date: dayjs().format('YYYY-MM-DD')
  })
  const [budgetForm, setBudgetForm] = useState({
    category: 'Продукты',
    limit_amount: ''
  })

  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [warning, setWarning] = useState('')
  const refreshRequestRef = useRef(0)

  const monthRange = useMemo(() => {
    const start = dayjs(month + '-01').startOf('month').format('YYYY-MM-DD')
    const end = dayjs(month + '-01').endOf('month').format('YYYY-MM-DD')
    return { start, end }
  }, [month])

  useEffect(() => {
    if (txForm.type === 'income') {
      setTxForm((prev) => ({ ...prev, category: incomeCategories[0] }))
    } else if (!expenseCategories.includes(txForm.category)) {
      setTxForm((prev) => ({ ...prev, category: expenseCategories[0] }))
    }
  }, [txForm.type, txForm.category])

  const refreshAll = useCallback(async () => {
    const requestID = ++refreshRequestRef.current
    setLoading(true)
    setError('')
    setWarning('')

    try {
      const [profileRes, txRes, budgetRes, summaryRes] = await Promise.all([
        api.get<User>('/api/v1/profile'),
        api.get<Transaction[]>('/api/v1/transactions', {
          params: {
            from: monthRange.start,
            to: monthRange.end,
            limit: 400
          }
        }),
        api.get<Budget[]>('/api/v1/budgets', { params: { month } }),
        api.get<ReportSummary>('/api/v1/reports/summary', {
          params: {
            from: monthRange.start,
            to: monthRange.end
          }
        })
      ])

      if (requestID !== refreshRequestRef.current) {
        return
      }

      setUser(profileRes.data)
      setTransactions(asArray(txRes.data))
      setBudgets(asArray(budgetRes.data))
      setSummary({
        ...summaryRes.data,
        expense_by_category: asArray(summaryRes.data?.expense_by_category),
        income_by_category: asArray(summaryRes.data?.income_by_category),
        daily_expense_trend: asArray(summaryRes.data?.daily_expense_trend)
      })

      try {
        const adviceRes = await api.get<AIAdviceResponse>('/api/v1/ai/advice', { params: { month } })
        if (requestID === refreshRequestRef.current) {
          setAdvice({
            ...adviceRes.data,
            advice: asArray(adviceRes.data?.advice),
            top_categories: asArray(adviceRes.data?.top_categories)
          })
        }
      } catch {
        if (requestID === refreshRequestRef.current) {
          setAdvice((prev) =>
            prev ?? {
              month,
              advice: ['AI-сервис временно недоступен. Основные данные загружены.'],
              top_categories: [],
              possible_savings: 0
            }
          )
          setWarning('AI-аналитика временно недоступна. Попробуйте обновить через пару секунд.')
        }
      }
    } catch (e: any) {
      if (requestID !== refreshRequestRef.current) {
        return
      }
      if (e?.response?.status === 401) {
        handleLogout()
      } else {
        setError(e?.response?.data?.error ?? 'Ошибка загрузки данных')
      }
    } finally {
      if (requestID === refreshRequestRef.current) {
        setLoading(false)
      }
    }
  }, [month, monthRange.end, monthRange.start])

  useEffect(() => {
    if (!token) {
      return
    }
    const timer = window.setTimeout(() => {
      void refreshAll()
    }, 220)
    return () => window.clearTimeout(timer)
  }, [token, month, refreshAll])

  const preventWheelChange = (e: WheelEvent<HTMLInputElement>) => {
    e.currentTarget.blur()
  }

  const handleAuth = async (ev: FormEvent) => {
    ev.preventDefault()
    setError('')
    try {
      const url = authMode === 'login' ? '/api/v1/auth/login' : '/api/v1/auth/register'
      const payload =
        authMode === 'login'
          ? { email: authForm.email, password: authForm.password }
          : { email: authForm.email, password: authForm.password, full_name: authForm.fullName }

      const res = await api.post<AuthResponse>(url, payload)
      localStorage.setItem('fintrack_token', res.data.token)
      setToken(res.data.token)
      setUser(res.data.user)
      setAuthForm({ email: '', password: '', fullName: '' })
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Ошибка авторизации')
    }
  }

  const handleLogout = () => {
    localStorage.removeItem('fintrack_token')
    setToken(null)
    setUser(null)
    setTransactions([])
    setBudgets([])
    setSummary(null)
    setAdvice(null)
    setTelegramLink(null)
  }

  const handleCreateTransaction = async (ev: FormEvent) => {
    ev.preventDefault()
    setError('')
    const amount = parseInputAmount(txForm.amount)
    if (amount === null) {
      setError('Укажи корректную сумму больше 0')
      return
    }

    try {
      const created = await api.post<Transaction>('/api/v1/transactions', {
        ...txForm,
        amount
      })
      setTransactions((prev) => [created.data, ...prev.filter((tx) => tx.id !== created.data.id)])
      setTxForm((prev) => ({ ...prev, amount: '', description: '' }))
      void refreshAll()
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Не удалось добавить операцию')
    }
  }

  const handleDeleteTransaction = async (id: string) => {
    try {
      await api.delete(`/api/v1/transactions/${id}`)
      setTransactions((prev) => prev.filter((tx) => tx.id !== id))
      void refreshAll()
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Не удалось удалить операцию')
    }
  }

  const handleSaveBudget = async (ev: FormEvent) => {
    ev.preventDefault()
    const limitAmount = parseInputAmount(budgetForm.limit_amount)
    if (limitAmount === null) {
      setError('Лимит должен быть числом больше 0')
      return
    }

    try {
      const saved = await api.post<Budget>('/api/v1/budgets', {
        category: budgetForm.category,
        month,
        limit_amount: limitAmount
      })
      setBudgets((prev) => {
        const sameMonth = dayjs(saved.data.month).format('YYYY-MM')
        const filtered = prev.filter((b) => !(b.category === saved.data.category && dayjs(b.month).format('YYYY-MM') === sameMonth))
        return [saved.data, ...filtered]
      })
      setBudgetForm((prev) => ({ ...prev, limit_amount: '' }))
      void refreshAll()
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Не удалось сохранить бюджет')
    }
  }

  const handleDeleteBudget = async (id: string) => {
    try {
      await api.delete(`/api/v1/budgets/${id}`)
      setBudgets((prev) => prev.filter((b) => b.id !== id))
      void refreshAll()
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Не удалось удалить бюджет')
    }
  }

  const generateTelegramToken = async () => {
    try {
      const res = await api.post<TelegramLinkResponse>('/api/v1/telegram/link-token')
      setTelegramLink(res.data)
    } catch (e: any) {
      setError(e?.response?.data?.error ?? 'Не удалось создать токен для Telegram')
    }
  }

  if (!token) {
    return (
      <div className="auth-shell">
        <div className="auth-glow auth-glow-a" />
        <div className="auth-glow auth-glow-b" />

        <div className="auth-layout">
          <aside className="auth-promo">
            <div className="auth-badge">FinTrack</div>
            <h1>Финансы без хаоса</h1>
            <p>Управляйте расходами, бюджетами и аналитикой в одном удобном сервисе.</p>
            <ul className="auth-points">
              <li>Быстрое добавление доходов и расходов</li>
              <li>Умная категоризация и Telegram-интеграция</li>
              <li>Наглядные отчеты по месяцам</li>
            </ul>
          </aside>

          <div className="auth-card">
            <h2>{authMode === 'login' ? 'Вход в аккаунт' : 'Создание аккаунта'}</h2>
            <p className="auth-hint">Для продолжения войдите или зарегистрируйтесь.</p>

            <div className="switch-row">
              <button type="button" className={authMode === 'login' ? 'active' : ''} onClick={() => setAuthMode('login')}>
                Вход
              </button>
              <button type="button" className={authMode === 'register' ? 'active' : ''} onClick={() => setAuthMode('register')}>
                Регистрация
              </button>
            </div>

            <form onSubmit={handleAuth} className="auth-form">
              {authMode === 'register' && (
                <label>
                  Имя
                  <input
                    value={authForm.fullName}
                    onChange={(e) => setAuthForm((prev) => ({ ...prev, fullName: e.target.value }))}
                    required
                  />
                </label>
              )}
              <label>
                Email
                <input
                  type="email"
                  value={authForm.email}
                  onChange={(e) => setAuthForm((prev) => ({ ...prev, email: e.target.value }))}
                  required
                />
              </label>
              <label>
                Пароль
                <input
                  type="password"
                  value={authForm.password}
                  onChange={(e) => setAuthForm((prev) => ({ ...prev, password: e.target.value }))}
                  required
                />
              </label>
              <button type="submit">{authMode === 'login' ? 'Войти' : 'Создать аккаунт'}</button>
            </form>

            {error && <div className="error-box">{error}</div>}
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="app-shell">
      <div className="bg-shape shape-a" />
      <div className="bg-shape shape-b" />

      <div className="app-shell-inner">
        <header className="topbar">
          <div className="brand-wrap">
            <div className="brand-mark">FT</div>
            <div>
              <div className="brand-title">FinTrack</div>
              <div className="brand-subtitle">Персональный финансовый ассистент</div>
            </div>
          </div>

          <nav className="top-nav" aria-label="Навигация">
            <NavLink to="/overview" className={({ isActive }) => (isActive ? 'nav-link active' : 'nav-link')}>
              Обзор
            </NavLink>
            <NavLink to="/analytics" className={({ isActive }) => (isActive ? 'nav-link active' : 'nav-link')}>
              Аналитика
            </NavLink>
          </nav>

          <div className="toolbar">
            <div className="user-chip">
              <strong>{user?.full_name}</strong>
              <span>{user?.email}</span>
            </div>
            <label className="month-picker">
              Период
              <input
                type="month"
                value={month}
                onWheel={preventWheelChange}
                onChange={(e) => {
                  const nextMonth = e.target.value
                  if (/^\d{4}-\d{2}$/.test(nextMonth)) {
                    setMonth(nextMonth)
                  }
                }}
              />
            </label>
            <button type="button" className="ghost" onClick={() => void refreshAll()}>
              Обновить
            </button>
            <button type="button" className="danger" onClick={handleLogout}>
              Выйти
            </button>
          </div>
        </header>

        {error && <div className="error-box">{error}</div>}
        {warning && <div className="info-box">{warning}</div>}
        {loading && <div className="info-box">Обновляю данные...</div>}

        <main>
          <Routes>
            <Route
              path="/overview"
              element={
                <OverviewPage
                  summary={summary}
                  txForm={txForm}
                  setTxForm={setTxForm}
                  budgetForm={budgetForm}
                  setBudgetForm={setBudgetForm}
                  transactions={transactions}
                  budgets={budgets}
                  telegramLink={telegramLink}
                  handleCreateTransaction={handleCreateTransaction}
                  handleDeleteTransaction={handleDeleteTransaction}
                  handleSaveBudget={handleSaveBudget}
                  handleDeleteBudget={handleDeleteBudget}
                  generateTelegramToken={generateTelegramToken}
                  preventWheelChange={preventWheelChange}
                />
              }
            />
            <Route path="/analytics" element={<AnalyticsPage summary={summary} advice={advice} />} />
            <Route path="*" element={<Navigate to="/overview" replace />} />
          </Routes>
        </main>
      </div>
    </div>
  )
}

type OverviewProps = {
  summary: ReportSummary | null
  txForm: {
    type: TxType
    category: string
    amount: string
    description: string
    transaction_date: string
  }
  setTxForm: Dispatch<
    SetStateAction<{
      type: TxType
      category: string
      amount: string
      description: string
      transaction_date: string
    }>
  >
  budgetForm: {
    category: string
    limit_amount: string
  }
  setBudgetForm: Dispatch<
    SetStateAction<{
      category: string
      limit_amount: string
    }>
  >
  transactions: Transaction[]
  budgets: Budget[]
  telegramLink: TelegramLinkResponse | null
  handleCreateTransaction: (ev: FormEvent) => Promise<void>
  handleDeleteTransaction: (id: string) => Promise<void>
  handleSaveBudget: (ev: FormEvent) => Promise<void>
  handleDeleteBudget: (id: string) => Promise<void>
  generateTelegramToken: () => Promise<void>
  preventWheelChange: (e: WheelEvent<HTMLInputElement>) => void
}

function OverviewPage(props: OverviewProps) {
  return (
    <div className="route-layout">
      <section className="cards compact">
        <article className="card metric income">
          <h3>Доходы</h3>
          <strong>{props.summary?.total_income.toFixed(2) ?? '0.00'} ₽</strong>
          <small>Поступления за выбранный период</small>
        </article>
        <article className="card metric expense">
          <h3>Расходы</h3>
          <strong>{props.summary?.total_expense.toFixed(2) ?? '0.00'} ₽</strong>
          <small>Сумма всех трат за месяц</small>
        </article>
        <article className="card metric balance">
          <h3>Баланс</h3>
          <strong>{props.summary?.balance.toFixed(2) ?? '0.00'} ₽</strong>
          <small>Доходы минус расходы</small>
        </article>
      </section>

      <section className="grid-two">
        <article className="panel form-panel">
          <h2>Новая операция</h2>
          <p className="panel-text">Добавляй операции вручную, чтобы статистика всегда была актуальной.</p>
          <form onSubmit={props.handleCreateTransaction} className="inline-form">
            <label>
              Тип
              <select
                value={props.txForm.type}
                onChange={(e) => props.setTxForm((prev) => ({ ...prev, type: e.target.value as TxType }))}
              >
                <option value="expense">Расход</option>
                <option value="income">Доход</option>
              </select>
            </label>

            <label>
              Категория
              <select
                value={props.txForm.category}
                onChange={(e) => props.setTxForm((prev) => ({ ...prev, category: e.target.value }))}
              >
                {(props.txForm.type === 'expense' ? expenseCategories : incomeCategories).map((cat) => (
                  <option key={cat} value={cat}>
                    {cat}
                  </option>
                ))}
              </select>
            </label>

            <label>
              Сумма
              <input
                type="text"
                inputMode="decimal"
                value={props.txForm.amount}
                onWheel={props.preventWheelChange}
                onChange={(e) => props.setTxForm((prev) => ({ ...prev, amount: e.target.value }))}
                placeholder="Например: 450.50"
                required
              />
            </label>

            <label>
              Дата
              <input
                type="date"
                value={props.txForm.transaction_date}
                onChange={(e) => props.setTxForm((prev) => ({ ...prev, transaction_date: e.target.value }))}
                required
              />
            </label>

            <label className="full">
              Описание
              <input
                value={props.txForm.description}
                onChange={(e) => props.setTxForm((prev) => ({ ...prev, description: e.target.value }))}
                placeholder="Кратко: магазин, подписка, такси"
              />
            </label>

            <button type="submit">Добавить</button>
          </form>
        </article>

        <article className="panel form-panel">
          <h2>Бюджеты</h2>
          <p className="panel-text">Задай лимиты по категориям и следи за превышениями.</p>
          <form onSubmit={props.handleSaveBudget} className="inline-form two-col">
            <label>
              Категория
              <select
                value={props.budgetForm.category}
                onChange={(e) => props.setBudgetForm((prev) => ({ ...prev, category: e.target.value }))}
              >
                {expenseCategories.map((cat) => (
                  <option key={cat} value={cat}>
                    {cat}
                  </option>
                ))}
              </select>
            </label>

            <label>
              Лимит
              <input
                type="text"
                inputMode="decimal"
                value={props.budgetForm.limit_amount}
                onWheel={props.preventWheelChange}
                onChange={(e) => props.setBudgetForm((prev) => ({ ...prev, limit_amount: e.target.value }))}
                placeholder="Например: 15000"
                required
              />
            </label>
            <button type="submit">Сохранить бюджет</button>
          </form>

          <div className="budget-list">
            {props.budgets.length === 0 ? (
              <p>Пока нет бюджетов на выбранный месяц.</p>
            ) : (
              props.budgets.map((b) => (
                <div className="budget-item" key={b.id}>
                  <span>
                    {b.category} · {Number(b.limit_amount).toFixed(2)} ₽
                  </span>
                  <button type="button" className="danger" onClick={() => void props.handleDeleteBudget(b.id)}>
                    удалить
                  </button>
                </div>
              ))
            )}
          </div>
        </article>
      </section>

      <section className="grid-two">
        <article className="panel">
          <h2>Telegram-бот</h2>
          <p className="panel-text">Бот поддерживает текстовые команды и скриншоты операций.</p>
          <p>
            1. Нажми кнопку ниже и получи токен привязки.
            <br />
            2. Отправь боту команду вида <code>/start &lt;token&gt;</code>.
            <br />
            3. После привязки можешь отправлять как текст, так и скриншоты из банковского приложения.
          </p>

          <button type="button" onClick={() => void props.generateTelegramToken()}>
            Сгенерировать токен
          </button>

          {props.telegramLink && (
            <div className="token-box">
              <div>
                Команда: <code>{props.telegramLink.command}</code>
              </div>
              <div>Истекает: {dayjs(props.telegramLink.expires_at).format('DD.MM.YYYY HH:mm')}</div>
            </div>
          )}
        </article>

        <article className="panel">
          <h2>Последние операции</h2>
          <div className="table-wrap slim">
            <table>
              <thead>
                <tr>
                  <th>Дата</th>
                  <th>Категория</th>
                  <th>Описание</th>
                  <th>Сумма</th>
                  <th>Источник</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {props.transactions.map((tx) => (
                  <tr key={tx.id}>
                    <td>{dayjs(tx.transaction_date).format('DD.MM')}</td>
                    <td>{tx.category}</td>
                    <td>{tx.description || 'Без описания'}</td>
                    <td className={tx.type === 'income' ? 'positive' : 'negative'}>
                      {tx.type === 'income' ? '+' : '-'} {Number(tx.amount).toFixed(2)} ₽
                    </td>
                    <td>{tx.source}</td>
                    <td>
                      <button type="button" className="danger" onClick={() => void props.handleDeleteTransaction(tx.id)}>
                        x
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </article>
      </section>
    </div>
  )
}

type AnalyticsProps = {
  summary: ReportSummary | null
  advice: AIAdviceResponse | null
}

function AnalyticsPage({ summary, advice }: AnalyticsProps) {
  const expenseByCategory = summary?.expense_by_category ?? []
  const dailyTrend = summary?.daily_expense_trend ?? []
  const incomeByCategory = summary?.income_by_category ?? []

  return (
    <div className="route-layout">
      <section className="cards">
        <article className="card metric wide">
          <h3>Потенциал экономии</h3>
          <strong>{advice?.possible_savings.toFixed(2) ?? '0.00'} ₽</strong>
          <small>Расчёт на основании бюджета и структуры расходов</small>
        </article>
        <article className="card metric wide">
          <h3>Топ категорий расходов</h3>
          <strong>{advice?.top_categories?.slice(0, 3).join(', ') || 'нет данных'}</strong>
          <small>Для выбранного месяца</small>
        </article>
      </section>

      <section className="grid-two">
        <article className="panel chart-panel">
          <h2>Расходы по категориям</h2>
          <p className="panel-text">Показывает структуру расходов и самые тяжелые категории.</p>
          <div className="chart-wrap">
            <ResponsiveContainer width="100%" height={290}>
              <PieChart>
                <Pie data={expenseByCategory} dataKey="total" nameKey="category" outerRadius={104} label>
                  {expenseByCategory.map((_, idx) => (
                    <Cell key={`pie-${idx}`} fill={chartPalette[idx % chartPalette.length]} />
                  ))}
                </Pie>
                <Tooltip formatter={(value: number) => `${Number(value).toFixed(2)} ₽`} />
              </PieChart>
            </ResponsiveContainer>
          </div>
        </article>

        <article className="panel chart-panel">
          <h2>Динамика расходов</h2>
          <p className="panel-text">Ежедневный тренд, чтобы увидеть всплески трат.</p>
          <div className="chart-wrap">
            <ResponsiveContainer width="100%" height={290}>
              <LineChart data={dailyTrend}>
                <CartesianGrid strokeDasharray="4 4" />
                <XAxis dataKey="date" tickFormatter={(d) => dayjs(d).format('DD.MM')} />
                <YAxis />
                <Tooltip
                  formatter={(value: number) => `${Number(value).toFixed(2)} ₽`}
                  labelFormatter={(label) => dayjs(label).format('DD.MM.YYYY')}
                />
                <Line dataKey="total" stroke="#6478c9" strokeWidth={2.5} dot={false} />
              </LineChart>
            </ResponsiveContainer>
          </div>
        </article>
      </section>

      <section className="grid-two">
        <article className="panel chart-panel">
          <h2>Доходы по категориям</h2>
          <p className="panel-text">Сравни источники дохода в текущем периоде.</p>
          <div className="chart-wrap">
            <ResponsiveContainer width="100%" height={260}>
              <BarChart data={incomeByCategory}>
                <CartesianGrid strokeDasharray="4 4" />
                <XAxis dataKey="category" />
                <YAxis />
                <Tooltip formatter={(value: number) => `${Number(value).toFixed(2)} ₽`} />
                <Bar dataKey="total" fill="#8799d8" radius={[8, 8, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </article>

        <article className="panel">
          <h2>AI-рекомендации</h2>
          <p className="panel-text">Короткие советы по оптимизации бюджета.</p>
          <ul className="advice-list">
            {(advice?.advice ?? []).map((line, idx) => (
              <li key={idx}>{line}</li>
            ))}
          </ul>
        </article>
      </section>
    </div>
  )
}

export default App
