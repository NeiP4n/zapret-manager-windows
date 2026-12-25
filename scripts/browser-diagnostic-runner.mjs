// Diagnostic collection never converts a failed gate into a passing run.
// Startup / browser transport failures remain fatal to the caller.
export function createDiagnosticRunner({collect=false, log=console.error}={}) {
  const failures=[];
  return {
    failures,
    async run(label, action) {
      try {
        return {ok:true,value:await action()};
      } catch(error) {
        if(!collect)throw error;
        const message=label+': '+(error instanceof Error?error.message:String(error));
        failures.push(message);
        log('FAIL '+message);
        return {ok:false};
      }
    },
    finish() {
      if(failures.length)throw Error(failures.join('\n'));
    },
  };
}
