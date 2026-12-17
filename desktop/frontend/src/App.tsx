import { ErrorBoundary } from "./components/ErrorBoundary";
import { Shell } from "./components/Shell";
import { WorkbenchProvider } from "./state/workbench";

function App() {
  return (
    <ErrorBoundary>
      <WorkbenchProvider>
        <Shell />
      </WorkbenchProvider>
    </ErrorBoundary>
  );
}

export default App;
