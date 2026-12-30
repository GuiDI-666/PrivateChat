import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BotConsoleApp } from './components/bot-console/BotConsoleApp';
import { DialogProvider } from './components/Dialogs';
import { ErrorBoundary } from './components/ErrorBoundary';
import './index.css';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ErrorBoundary>
      <DialogProvider>
        <BotConsoleApp />
      </DialogProvider>
    </ErrorBoundary>
  </StrictMode>,
);
