import { Navigate, Route, Routes } from 'react-router-dom'
import { Header } from './components/Header'
import { ConfirmHost } from './components/ui/confirm-dialog'
import { Toaster } from './components/ui/toaster'
import { TooltipProvider } from './components/ui/tooltip'
import { EquipmentPage } from './pages/EquipmentPage'
import { InterfacesPage } from './pages/InterfacesPage'
import { RunPage } from './pages/RunPage'
import { ScenariosPage } from './pages/ScenariosPage'
import { useApp } from './store/app'

export function App() {
  const active = useApp((s) => s.run.active)
  return (
    <TooltipProvider delayDuration={250}>
      <div className="flex h-full flex-col">
        <Header />
        <main className="min-h-0 flex-1">
          <Routes>
            <Route path="/equipment/:id?" element={<EquipmentPage />} />
            <Route path="/scenarios/:id?" element={<ScenariosPage />} />
            <Route path="/run" element={<RunPage />} />
            <Route path="/interfaces" element={<InterfacesPage />} />
            <Route path="*" element={<Navigate to={active ? '/run' : '/scenarios'} replace />} />
          </Routes>
        </main>
      </div>
      <ConfirmHost />
      <Toaster />
    </TooltipProvider>
  )
}
