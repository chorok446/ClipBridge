package kr.clipbridge;
import android.app.Activity;
import android.os.Bundle;
import android.widget.*;

public final class QuickActivity extends Activity {
    private boolean started;
    @Override public void onCreate(Bundle state){
        super.onCreate(state);
        TextView v=new TextView(this);
        v.setPadding(64,52,64,52);v.setText("ClipBridge  ·  연결 중…");setContentView(v);
    }
    @Override public void onWindowFocusChanged(boolean focused){
        super.onWindowFocusChanged(focused);
        if(focused && !started){
            started=true;
            Transfer.run(this,getIntent().getAction(),"","",null,(ok,msg)->{
                Toast.makeText(this,msg,Toast.LENGTH_SHORT).show();
                finish();
            });
        }
    }
}
