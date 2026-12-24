package kr.clipbridge;

import android.app.*;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.provider.Settings;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.*;
import android.text.InputType;
import android.view.*;
import android.widget.*;
import java.util.ArrayList;

public final class MainActivity extends Activity {
    private static final int GREEN=0xff006958, INK=0xff172f32, MUTED=0xff486064;
    private LinearLayout layout;
    private EditText ip, code;
    private TextView status;
    private final ArrayList<Button> controls=new ArrayList<>();
    private String shared;
    private Uri photo;
    private TextView autoState;
    private Button configure, stop;
    private final SharedPreferences.OnSharedPreferenceChangeListener observer = (p, key) -> refreshMode();
    private final Runnable refresh = this::refreshMode;

    @Override protected void onResume() {
        super.onResume();
        Transfer.settings(this).registerOnSharedPreferenceChangeListener(observer);
        refreshMode();
        layout.postDelayed(refresh,800);
    }
    @Override protected void onPause() {
        layout.removeCallbacks(refresh);
        Transfer.settings(this).unregisterOnSharedPreferenceChangeListener(observer);
        super.onPause();
    }
    private void refreshMode() {
        if (autoState == null) return;
        int mode = ClipboardService.mode(this);
        boolean ready = ClipboardService.connected() || ClipboardService.authorized(this);
        if (mode == AutoPolicy.OFF) {
            autoState.setText("현재 수동 공유 중입니다.");
        } else if (!ready) {
            autoState.setText("접근성 설정에서 ClipBridge 서비스를 켜 주세요.");
        } else {
            autoState.setText(mode == AutoPolicy.BOTH ? "양방향 자동 공유 사용 중" : "휴대폰에서 자동 보내기 사용 중");
        }
        configure.setText(mode == AutoPolicy.OFF ? "자동 공유 설정" : !ready ? "접근성 설정 열기" : "공유 방식 변경");
        stop.setVisibility(mode == AutoPolicy.OFF ? View.GONE : View.VISIBLE);
    }
    private void chooseMode() {
        if (ClipboardService.mode(this)!=AutoPolicy.OFF && !ClipboardService.connected()) {
            openAccessibility();
            return;
        }
        new AlertDialog.Builder(this).setTitle("자동으로 공유할까요?")
            .setMessage("접근성 서비스가 복사 버튼과 복사 알림 문구를 확인합니다. 복사할 때 짧은 창이 나타나며, 클립보드의 텍스트와 선택한 경우 이미지가 등록한 허브를 통해 연결된 내 기기에 전달됩니다.\n\n비밀번호 등 민감한 내용도 포함될 수 있습니다. 양방향 모드에서는 컴퓨터에서 보낸 텍스트가 휴대폰 클립보드를 바꿉니다. 앱 또는 알림에서 언제든지 중지할 수 있습니다.")
            .setNegativeButton("취소",null)
            .setNeutralButton("보내기만",(d,w)->enableAuto(AutoPolicy.SEND))
            .setPositiveButton("양방향",(d,w)->enableAuto(AutoPolicy.BOTH)).show();
    }
    private void enableAuto(int mode) {
        ClipboardService.setMode(this,mode);
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS},41);
        } else openAccessibility();
    }
    @Override public void onRequestPermissionsResult(int request,String[] permissions,int[] results) {
        super.onRequestPermissionsResult(request,permissions,results);
        if (request==41 && ClipboardService.mode(this)!=AutoPolicy.OFF) openAccessibility();
    }
    private void openAccessibility() {
        if (!ClipboardService.connected()) {
            try { startActivity(new Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS)); }
            catch (android.content.ActivityNotFoundException e) { status.setText("설정 → 접근성에서 ClipBridge를 켜세요."); }
        }
        refreshMode();
    }
    private void addAutoControls() {
        label("자동 공유",21,INK,24);
        autoState=label("",15,GREEN,8);
        CheckBox images = new CheckBox(this);
        images.setText("복사한 사진과 스크린샷도 자동 전송");
        images.setTextSize(15);
        images.setTextColor(INK);
        images.setChecked(Transfer.settings(this).getBoolean(ClipImage.AUTO,false));
        images.setOnCheckedChangeListener((v,checked)->Transfer.settings(this).edit().putBoolean(ClipImage.AUTO,checked).apply());
        add(images,8);
        configure=button("자동 공유 설정",true,this::chooseMode);
        stop=button("자동 공유 중지",false,()->{
            ClipboardService.setMode(this,AutoPolicy.OFF);
            status.setText("자동 공유를 중지했습니다.");
        });
        refreshMode();
    }

    private int dp(int n){return Math.round(getResources().getDisplayMetrics().density*n);}
    private <T extends View> T add(T v,int gap){
        LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(-1,-2);
        p.topMargin=dp(gap);layout.addView(v,p);return v;
    }
    private TextView label(String s,int size,int color,int gap){
        TextView v=new TextView(this);v.setText(s);v.setTextSize(size);v.setTextColor(color);
        v.setLineSpacing(dp(3),1);if(size>20)v.setTypeface(Typeface.DEFAULT_BOLD);
        return add(v,gap);
    }
    private GradientDrawable bg(int color){
        GradientDrawable d=new GradientDrawable();d.setColor(color);d.setCornerRadius(dp(14));return d;
    }
    private Button button(String title,boolean main,Runnable task){
        Button b=new Button(this);b.setText(title);b.setTextSize(16);b.setAllCaps(false);b.setMinHeight(dp(56));
        b.setTextColor(main?Color.WHITE:GREEN);b.setBackground(bg(main?GREEN:0xffdfeeea));
        b.setOnClickListener(v->task.run());controls.add(b);return add(b,12);
    }
    private EditText input(String hint,String value){
        EditText field=new EditText(this);field.setSingleLine();field.setHint(hint);field.setText(value);
        field.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        field.setTextSize(16);field.setTextColor(INK);field.setBackground(bg(Color.WHITE));
        field.setPadding(dp(14),dp(16),dp(14),dp(16));return add(field,12);
    }
    @Override public void onCreate(Bundle b){
        super.onCreate(b);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        ScrollView scroll=new ScrollView(this);
        scroll.setOnApplyWindowInsetsListener((v,insets)->{
            v.setPadding(insets.getSystemWindowInsetLeft(),insets.getSystemWindowInsetTop(),
                insets.getSystemWindowInsetRight(),insets.getSystemWindowInsetBottom());return insets;
        });
        layout=new LinearLayout(this);layout.setOrientation(LinearLayout.VERTICAL);
        layout.setPadding(dp(24),dp(24),dp(24),dp(28));scroll.addView(layout);setContentView(scroll);
        Intent i=getIntent();
        if(Intent.ACTION_SEND.equals(i.getAction())){
            CharSequence s=i.getCharSequenceExtra(Intent.EXTRA_TEXT);
            if (i.getType()!=null && i.getType().startsWith("image/")) {
                Object stream=i.getParcelableExtra(Intent.EXTRA_STREAM);
                if (stream instanceof Uri && "content".equals(((Uri)stream).getScheme())) photo=(Uri)stream;
                if (photo==null) photo=ClipImage.fromClip(i.getClipData());
                if (photo==null) {Toast.makeText(this,ClipImage.unavailable(),Toast.LENGTH_LONG).show();finish();return;}
            } else if(s!=null)shared=s.toString();
        }
        render("");
    }
    private void render(String message){
        layout.removeAllViews();controls.clear();autoState=null;
        label("ClipBridge",18,GREEN,0).setTypeface(Typeface.DEFAULT_BOLD);
        if(Transfer.host(this).isEmpty()){
            label("Mac 허브 연결",28,INK,26);
            label("Mac의 ‘기기 추가’에서 표시되는 IP와 일회용 연결 코드를 입력하세요.",15,MUTED,10);
            Uri uri=getIntent().getData();
            boolean link=uri!=null && "clipbridge".equals(uri.getScheme()) && "join".equals(uri.getHost());
            ip=input("허브 IP  ·  192.168.0.10",link?uri.getQueryParameter("host"):"");
            code=input("연결 코드",link?uri.getQueryParameter("code"):"");
            button("이 허브에 연결",true,()->transfer("pair",null));
            label("직접 발급한 코드만 사용하세요. 코드는 한 번만 사용할 수 있고 2분 뒤 만료됩니다.",14,MUTED,18);
        }else{
            label("클립보드 공유",28,INK,26);
            label("등록한 허브    "+Transfer.host(this),15,MUTED,10);
            if(photo!=null){
                label("선택한 사진 한 장을 연결된 컴퓨터의 클립보드로 보냅니다.",16,INK,24);
                button("이미지 보내기",true,()->transfer("put",null));
                button("취소",false,this::finish);
            }else if(shared!=null){
                label("공유 메뉴에서 받은 텍스트",16,GREEN,24);
                label(shared,16,INK,8).setMaxLines(4);
                button("이 텍스트 보내기",true,()->transfer("put",shared));
                button("취소",false,this::finish);
            }else{
                addAutoControls();
                label("수동 공유",21,INK,22);
                button("↑   현재 복사본 보내기",false,()->transfer("put",null));
                button("↓   최근 항목 받기",false,()->transfer("get",null));
                label("빠른 설정에서 바로 쓰기",21,INK,32);
                label("빠른 설정 편집에서 ‘복사본 보내기’와 ‘복사본 받기’를 추가하세요. 앱을 열지 않고도 한 번에 전송할 수 있어요.",15,MUTED,10);
                button("이 기기 연결 삭제",false,()->new AlertDialog.Builder(this).setTitle("허브 연결을 삭제할까요?")
                    .setMessage("다시 사용하려면 새 연결 코드가 필요합니다.").setNegativeButton("취소",null)
                    .setPositiveButton("삭제",(d,w)->{ClipboardService.setMode(this,AutoPolicy.OFF);Transfer.settings(this).edit().clear().apply();getIntent().setData(null);render("");}).show());
            }
        }
        status=label(message,15,GREEN,20);status.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
    }
    private void transfer(String op,String text){
        boolean pairing="pair".equals(op);
        controls.forEach(v->v.setEnabled(false));status.setText("허브에 연결 중…");
        Transfer.run(this,op,pairing?ip.getText().toString():"",pairing?code.getText().toString():"",text,op.equals("put")?photo:null,(ok,msg)->{
            if(isDestroyed() || isFinishing())return;
            controls.forEach(v->v.setEnabled(true));
            if(ok && pairing){getIntent().setData(null);render(msg);}
            else if(ok && (text!=null || photo!=null)){Toast.makeText(this,msg,Toast.LENGTH_SHORT).show();finish();}
            else{status.setText(msg);status.setTextColor(ok?GREEN:0xffa63429);}
        });
    }
}
