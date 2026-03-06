export type TxType = 'income' | 'expense'

export interface User {
  id: string
  email: string
  full_name: string
  telegram_chat_id?: number
  created_at: string
}

export interface AuthResponse {
  token: string
  user: User
}

export interface Transaction {
  id: string
  user_id: string
  type: TxType
  category: string
  amount: number
  description: string
  transaction_date: string
  source: string
  created_at: string
}

export interface Budget {
  id: string
  user_id: string
  category: string
  month: string
  limit_amount: number
  created_at: string
}

export interface CategoryTotal {
  category: string
  total: number
}

export interface DailyTotal {
  date: string
  total: number
}

export interface ReportSummary {
  from: string
  to: string
  total_income: number
  total_expense: number
  balance: number
  expense_by_category: CategoryTotal[]
  income_by_category: CategoryTotal[]
  daily_expense_trend: DailyTotal[]
}

export interface AIAdviceResponse {
  month: string
  advice: string[]
  top_categories: string[]
  possible_savings: number
}

export interface TelegramLinkResponse {
  token: string
  expires_at: string
  command: string
}
