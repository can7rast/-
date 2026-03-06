import React from 'react'

type Props = {
  children: React.ReactNode
}

type State = {
  hasError: boolean
  message: string
}

export class ErrorBoundary extends React.Component<Props, State> {
  constructor(props: Props) {
    super(props)
    this.state = { hasError: false, message: '' }
  }

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, message: error?.message ?? 'Неизвестная ошибка интерфейса' }
  }

  componentDidCatch(error: Error, errorInfo: React.ErrorInfo): void {
    console.error('UI crash:', error, errorInfo)
  }

  handleReload = () => {
    window.location.reload()
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="app-crash-shell">
          <div className="app-crash-card">
            <h2>Интерфейс временно недоступен</h2>
            <p>Произошла ошибка в UI. Данные в базе не потеряны.</p>
            <pre>{this.state.message}</pre>
            <button onClick={this.handleReload}>Перезагрузить страницу</button>
          </div>
        </div>
      )
    }

    return this.props.children
  }
}
